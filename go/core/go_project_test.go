package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateGoProjectSkeleton(t *testing.T) {
	tmp := t.TempDir()
	full, err := CreateProjectWithType("GoDemo", tmp, "go")
	if err != nil {
		t.Fatalf("CreateProjectWithType: %v", err)
	}

	cfgPath := filepath.Join(full, ".pmconfig", "config.json")
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("config missing: %v", err)
	}
	goMod, err := os.ReadFile(filepath.Join(full, "go.mod"))
	if err != nil {
		t.Fatalf("go.mod missing: %v", err)
	}
	if !strings.Contains(string(goMod), "module GoDemo") {
		t.Errorf("go.mod content = %q", goMod)
	}
	mainGo, err := os.ReadFile(filepath.Join(full, "main", "main.go"))
	if err != nil {
		t.Fatalf("main/main.go missing: %v", err)
	}
	if !strings.Contains(string(mainGo), "package main") || !strings.Contains(string(mainGo), "Hello from GoDemo!") {
		t.Errorf("main.go content = %q", mainGo)
	}

	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}
	if proj.BuildSystem() != "go" {
		t.Errorf("BuildSystem = %q, want go", proj.BuildSystem())
	}
	if proj.Config().Language != "GO" || proj.Config().MainFile != "main.go" {
		t.Errorf("unexpected go config: %+v", proj.Config())
	}
	if got := proj.GoOptions().Entry; got != "./main" {
		t.Errorf("GoOptions.Entry = %q, want ./main", got)
	}

	if _, err := CreateProjectWithType("BadType", tmp, "rust"); err == nil {
		t.Errorf("unsupported project type should error")
	}
}

// 没有 pm 配置但有 go.mod 的目录，加载时自动生成默认 Go 配置。
func TestLoadProjectAutoDetectsGoMod(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ExistingGo")
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/existing\n\ngo 1.21\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	proj, err := LoadProject(root)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	if proj.BuildSystem() != "go" {
		t.Errorf("BuildSystem = %q, want go", proj.BuildSystem())
	}
	if got := proj.GoOptions().Entry; got != "." {
		t.Errorf("auto-detected Go entry = %q, want .", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".pmconfig", "config.json")); err != nil {
		t.Errorf("default config was not written: %v", err)
	}
}

func TestDeriveGoEntryAndBuildTags(t *testing.T) {
	cases := map[string]string{
		"main/main.go":    "./main",
		"main.go":         ".",
		"":                ".",
		"cmd/app/main.go": "./cmd/app",
	}
	for in, want := range cases {
		if got := deriveGoEntry(in); got != want {
			t.Errorf("deriveGoEntry(%q) = %q, want %q", in, got, want)
		}
	}
	if got := normalizeBuildTags([]string{"dev", " linux,amd64 ", ""}); got != "dev,linux,amd64" {
		t.Errorf("normalizeBuildTags = %q", got)
	}
}

func TestGoProjectBuildRunClean(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}

	tmp := t.TempDir()
	full, err := CreateProjectWithType("GoApp", tmp, "go")
	if err != nil {
		t.Fatal(err)
	}
	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}

	log, err := proj.BuildCapture(false)
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, log)
	}
	exe := proj.ResolveExecutable()
	want := filepath.Join(full, "output", "debug", "bin", "GoApp")
	if exe != want {
		t.Fatalf("ResolveExecutable = %q, want %q\n%s", exe, want, log)
	}

	cmd, err := proj.RunCommand()
	if err != nil {
		t.Fatalf("RunCommand: %v", err)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "Hello from GoApp!") {
		t.Errorf("unexpected program output: %q", out)
	}

	// release 模式输出到 output/release/bin
	cfg := proj.Config()
	cfg.BuildMode = BuildModeRelease
	if err := proj.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if log, err := proj.BuildCapture(false); err != nil {
		t.Fatalf("release build failed: %v\n%s", err, log)
	}
	relExe := filepath.Join(full, "output", "release", "bin", "GoApp")
	if got := proj.ResolveExecutable(); got != relExe {
		t.Errorf("release ResolveExecutable = %q, want %q", got, relExe)
	}
	if _, err := os.Stat(relExe); err != nil {
		t.Errorf("release binary missing: %v", err)
	}

	if err := proj.Clean(); err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if _, err := os.Stat(relExe); !os.IsNotExist(err) {
		t.Errorf("binary should be removed by Clean, stat err = %v", err)
	}
}

// go.mod 在子目录（go.module_dir）时也能正常构建与运行。
func TestGoProjectModuleDir(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}

	tmp := t.TempDir()
	full, err := CreateProjectWithType("GoSub", tmp, "go")
	if err != nil {
		t.Fatal(err)
	}
	moduleDir := filepath.Join(full, "gocode")
	if err := os.MkdirAll(filepath.Join(moduleDir, "cmd"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(full, "go.mod"), filepath.Join(moduleDir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	mainData, err := os.ReadFile(filepath.Join(full, "main", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "cmd", "main.go"), mainData, 0644); err != nil {
		t.Fatal(err)
	}

	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}
	cfg := proj.Config()
	cfg.Go = &GoOptions{ModuleDir: "gocode", Entry: "./cmd"}
	if err := proj.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	log, err := proj.BuildCapture(false)
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, log)
	}
	if exe := proj.ResolveExecutable(); exe == "" {
		t.Fatalf("no executable produced\n%s", log)
	}
	cmd, err := proj.RunCommand()
	if err != nil {
		t.Fatalf("RunCommand: %v", err)
	}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Hello from GoSub!") {
		t.Errorf("run output = %q, err = %v", out, err)
	}
}

func TestGoProjectCrossCompileWindows(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}

	tmp := t.TempDir()
	full, err := CreateProjectWithType("GoCross", tmp, "go")
	if err != nil {
		t.Fatal(err)
	}
	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}

	cfg := proj.Config()
	cfg.BuildMode = BuildModeRelease
	cfg.Platforms = []string{"linux-amd64", "windows-amd64"}
	cfg.TargetPlatform = "windows-amd64"
	if err := proj.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	log, err := proj.BuildCaptureForPlatform("windows-amd64", false)
	if err != nil {
		t.Fatalf("cross build failed: %v\n%s", err, log)
	}

	exe := proj.ResolveExecutableForPlatform("windows-amd64")
	want := filepath.Join(full, "output", "windows-amd64", "release", "bin", "GoCross.exe")
	if exe != want {
		t.Fatalf("resolved = %q, want %q\n%s", exe, want, log)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 2 || string(data[:2]) != "MZ" {
		preview := data
		if len(preview) > 2 {
			preview = preview[:2]
		}
		t.Errorf("produced file is not a PE executable (first bytes %q)", preview)
	}
}
