package core

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// newSolutionFixture 创建包含两个项目的临时工作区，返回工作区路径与 pmsln 文件路径
func newSolutionFixture(t *testing.T) (string, string, string, string) {
	t.Helper()
	ws := t.TempDir()
	corePath, err := CreateProject("core", ws)
	if err != nil {
		t.Fatal(err)
	}
	appPath, err := CreateProject("app", ws)
	if err != nil {
		t.Fatal(err)
	}
	return ws, corePath, appPath, filepath.Join(ws, "demo.pmsln")
}

func TestSolutionFileRoundTripAndOrder(t *testing.T) {
	ws, corePath, appPath, slnPath := newSolutionFixture(t)

	sol := &SolutionFile{
		Path:           slnPath,
		Schema:         SolutionSchemaVersion,
		Name:           "demo",
		StartupProject: "app",
		Projects: []SolutionMember{
			{Name: "app", Path: "app"},
			{Name: "core", Path: "core"},
		},
		Configurations: map[string]SolutionConfig{
			"debug":   {BuildMode: BuildModeDebug},
			"release": {BuildMode: BuildModeRelease},
		},
		Dependencies: map[string][]string{
			"app": {"core"},
		},
	}
	if err := sol.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := LoadSolutionFile(slnPath)
	if err != nil {
		t.Fatalf("LoadSolutionFile: %v", err)
	}
	if err := loaded.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	order, err := loaded.BuildOrder()
	if err != nil {
		t.Fatalf("BuildOrder: %v", err)
	}
	if want := []string{"core", "app"}; !reflect.DeepEqual(order, want) {
		t.Errorf("BuildOrder = %v, want %v", order, want)
	}
	got, err := loaded.BuildOrderFor("app")
	if err != nil {
		t.Fatalf("BuildOrderFor: %v", err)
	}
	if want := []string{"core", "app"}; !reflect.DeepEqual(got, want) {
		t.Errorf("BuildOrderFor(app) = %v, want %v", got, want)
	}
	got, err = loaded.BuildOrderFor("core")
	if err != nil || !reflect.DeepEqual(got, []string{"core"}) {
		t.Errorf("BuildOrderFor(core) = %v, %v", got, err)
	}

	if p, err := loaded.ResolvePath("core"); err != nil || p != corePath {
		t.Errorf("ResolvePath(core) = %q, %v; want %q", p, err, corePath)
	}
	if p, err := loaded.ResolvePath("app"); err != nil || p != appPath {
		t.Errorf("ResolvePath(app) = %q, %v; want %q", p, err, appPath)
	}
	if got := loaded.BuildModeFor("", "release"); got != BuildModeRelease {
		t.Errorf("BuildModeFor(release) = %q", got)
	}
	if got := loaded.BuildModeFor("", "unknown"); got != "" {
		t.Errorf("BuildModeFor(unknown) = %q, want empty", got)
	}
	if got := loaded.Startup(); got != "app" {
		t.Errorf("Startup = %q, want app", got)
	}

	// 自动发现：子目录中也能找到上层 .pmsln
	if err := os.MkdirAll(filepath.Join(ws, "sub", "deep"), 0755); err != nil {
		t.Fatal(err)
	}
	found, err := DiscoverSolutionFile(filepath.Join(ws, "sub", "deep"))
	if err != nil || found != slnPath {
		t.Errorf("DiscoverSolutionFile = %q, %v; want %q", found, err, slnPath)
	}
}

func TestSolutionFileAddRemoveMember(t *testing.T) {
	ws, _, _, slnPath := newSolutionFixture(t)
	extraPath, err := CreateProject("extra", ws)
	if err != nil {
		t.Fatal(err)
	}

	sol := &SolutionFile{
		Path:           slnPath,
		Schema:         SolutionSchemaVersion,
		Name:           "demo",
		Projects:       []SolutionMember{{Name: "app", Path: "app"}, {Name: "core", Path: "core"}},
		StartupProject: "core",
		Dependencies:   map[string][]string{"app": {"core"}},
	}
	if err := sol.AddMember("extra", extraPath, true); err != nil {
		t.Fatalf("AddMember: %v", err)
	}
	if err := sol.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadSolutionFile(slnPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Projects) != 3 || reloaded.StartupProject != "extra" {
		t.Fatalf("unexpected solution after add: %+v", reloaded)
	}
	for _, m := range reloaded.Projects {
		if filepath.IsAbs(m.Path) {
			t.Errorf("member path should be relative, got %q", m.Path)
		}
	}

	// 移除被依赖的 core：app 的依赖引用与 startup 应一并清理
	if err := reloaded.RemoveMember("core"); err != nil {
		t.Fatalf("RemoveMember: %v", err)
	}
	if _, ok := reloaded.Dependencies["app"]; ok {
		t.Errorf("dependencies referencing removed member should be cleaned: %+v", reloaded.Dependencies)
	}
	if err := reloaded.Validate(); err != nil {
		t.Errorf("solution should be valid after remove: %v", err)
	}
}

func TestSolutionFileValidationErrors(t *testing.T) {
	_, _, _, slnPath := newSolutionFixture(t)
	makeValid := func() *SolutionFile {
		return &SolutionFile{
			Path:   slnPath,
			Schema: SolutionSchemaVersion,
			Name:   "demo",
			Projects: []SolutionMember{
				{Name: "core", Path: "core"},
				{Name: "app", Path: "app"},
			},
			Configurations: map[string]SolutionConfig{"debug": {BuildMode: BuildModeDebug}},
		}
	}

	cases := []struct {
		name string
		edit func(*SolutionFile)
		want string
	}{
		{"bad schema", func(s *SolutionFile) { s.Schema = 99 }, "unsupported solution schema"},
		{"no projects", func(s *SolutionFile) { s.Projects = nil }, "no projects"},
		{"duplicate member", func(s *SolutionFile) { s.Projects[1].Name = "core" }, "duplicate solution member"},
		{"missing path", func(s *SolutionFile) { s.Projects[0].Path = "missing" }, "does not exist"},
		{"unknown startup", func(s *SolutionFile) { s.StartupProject = "nope" }, "startup_project"},
		{"unknown dependency key", func(s *SolutionFile) {
			s.Dependencies = map[string][]string{"nope": {"core"}}
		}, "unknown project"},
		{"unknown dependency value", func(s *SolutionFile) {
			s.Dependencies = map[string][]string{"app": {"nope"}}
		}, "depends on unknown project"},
		{"cycle", func(s *SolutionFile) {
			s.Dependencies = map[string][]string{"app": {"core"}, "core": {"app"}}
		}, "cycle"},
		{"bad config mode", func(s *SolutionFile) {
			s.Configurations["debug"] = SolutionConfig{BuildMode: "fast"}
		}, "invalid build_mode"},
	}
	for _, tc := range cases {
		s := makeValid()
		tc.edit(s)
		err := s.Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: Validate = %v, want error containing %q", tc.name, err, tc.want)
		}
	}
}

func TestSolutionBuildOrderRespectsDeclarationOrder(t *testing.T) {
	_, _, _, slnPath := newSolutionFixture(t)
	sol := &SolutionFile{
		Path:   slnPath,
		Schema: SolutionSchemaVersion,
		Name:   "order",
		Projects: []SolutionMember{
			{Name: "b", Path: "app"},
			{Name: "a", Path: "core"},
		},
		Dependencies: map[string][]string{"b": {"a"}},
	}
	order, err := sol.BuildOrder()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "b"}; !reflect.DeepEqual(order, want) {
		t.Errorf("BuildOrder = %v, want %v", order, want)
	}
}

func TestDiscoverSolutionFileMultipleError(t *testing.T) {
	ws := t.TempDir()
	for _, name := range []string{"one.pmsln", "two.pmsln"} {
		if err := os.WriteFile(filepath.Join(ws, name), []byte("{}"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := DiscoverSolutionFile(ws); err == nil || !strings.Contains(err.Error(), "multiple .pmsln") {
		t.Errorf("expected multiple solution error, got %v", err)
	}
}
