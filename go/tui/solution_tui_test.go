package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rjf12138/project_manager/core"
)

// newTestSolutionModel 创建一个包含两个 Go 项目（slnlib ← slnapp）的临时解决方案
func newTestSolutionModel(t *testing.T) (SolutionModel, string) {
	t.Helper()
	t.Setenv("PM_CONFIG_ROOT", t.TempDir())
	ws := t.TempDir()
	if _, err := core.CreateProjectWithType("slnlib", ws, "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := core.CreateProjectWithType("slnapp", ws, "go"); err != nil {
		t.Fatal(err)
	}
	slnPath := filepath.Join(ws, "demo.pmsln")
	sol := &core.SolutionFile{
		Path:           slnPath,
		Schema:         core.SolutionSchemaVersion,
		Name:           "demo",
		StartupProject: "slnapp",
		Projects: []core.SolutionMember{
			{Name: "slnapp", Path: "slnapp"},
			{Name: "slnlib", Path: "slnlib"},
		},
		Configurations: map[string]core.SolutionConfig{
			"debug":   {BuildMode: core.BuildModeDebug},
			"release": {BuildMode: core.BuildModeRelease},
		},
		Dependencies: map[string][]string{"slnapp": {"slnlib"}},
	}
	if err := sol.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := core.LoadSolutionFile(slnPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded.Validate(); err != nil {
		t.Fatal(err)
	}
	m := NewSolutionModel(loaded)
	model, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return model.(SolutionModel), ws
}

func TestSolutionModelBasics(t *testing.T) {
	m, _ := newTestSolutionModel(t)

	if len(m.members) != 2 {
		t.Fatalf("members = %d, want 2", len(m.members))
	}
	// 按拓扑构建顺序展示：slnlib 先于 slnapp
	if m.members[0].name != "slnlib" || m.members[1].name != "slnapp" {
		t.Errorf("member order = %s, %s; want slnlib, slnapp", m.members[0].name, m.members[1].name)
	}
	if m.startup != "slnapp" {
		t.Errorf("startup = %q, want slnapp", m.startup)
	}
	if m.currentConfig() != "debug" {
		t.Errorf("default config = %q, want debug", m.currentConfig())
	}
	// 光标默认停在启动项目（slnapp 在构建顺序第 2 位）
	if m.cursor != 1 || m.selectedName() != "slnapp" {
		t.Errorf("initial cursor = %d (%q), want 1 (slnapp)", m.cursor, m.selectedName())
	}

	view := m.View()
	for _, want := range []string{"Solution: demo", "Build order: slnlib → slnapp", "slnapp", "* ", "o open project", "O open solution dir", "q quit"} {
		if !strings.Contains(view, want) {
			t.Errorf("solution view missing %q:\n%s", want, view)
		}
	}

	// 窄终端下帮助行应换行显示，不能被截断
	nm := m
	nmModel, _ := nm.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	nm = nmModel.(SolutionModel)
	narrowView := nm.View()
	for _, want := range []string{"p platform", "s switch solution", "o open project", "O open solution dir", "q quit"} {
		if !strings.Contains(narrowView, want) {
			t.Errorf("narrow view should still show %q:\n%s", want, narrowView)
		}
	}

	// 切换解决方案配置
	model, _ := m.Update(runeMsg("t"))
	m = model.(SolutionModel)
	if m.currentConfig() != "release" {
		t.Errorf("config after t = %q, want release", m.currentConfig())
	}
	if !strings.Contains(m.View(), "release") {
		t.Errorf("view should show release config:\n%s", m.View())
	}

	// 切换平台
	model, _ = m.Update(runeMsg("p"))
	m = model.(SolutionModel)
	if m.selectedPlatform() == "" {
		t.Errorf("platform after p should not be empty")
	}

	// 上下选择
	model, _ = m.Update(keyMsg(tea.KeyUp))
	m = model.(SolutionModel)
	if m.cursor != 0 {
		t.Errorf("cursor after up = %d, want 0", m.cursor)
	}
	model, _ = m.Update(keyMsg(tea.KeyDown))
	m = model.(SolutionModel)
	if m.cursor != 1 {
		t.Errorf("cursor after down = %d, want 1", m.cursor)
	}

	// Enter 默认操作：构建选中成员（成功后运行）
	model, enterCmd := m.Update(keyMsg(tea.KeyEnter))
	m = model.(SolutionModel)
	if !m.loading || enterCmd == nil {
		t.Errorf("enter should start build: loading=%v cmd=%v", m.loading, enterCmd)
	}
	// 构建完成消息（无 runAfter）后恢复空闲
	model, _ = m.Update(slnOperationDoneMsg{action: "Build", target: "slnapp", output: "ok", err: nil})
	m = model.(SolutionModel)
	if m.loading || m.statusType != "success" {
		t.Errorf("after done: loading=%v status=%q", m.loading, m.statusType)
	}

	// 构建完成消息更新状态
	m.loading = true
	model, _ = m.Update(slnOperationDoneMsg{action: "Build", target: "all", output: "ok", err: nil})
	m = model.(SolutionModel)
	if m.loading || m.statusType != "success" {
		t.Errorf("after done: loading=%v status=%q", m.loading, m.statusType)
	}
}

// 解决方案切换：s 打开选择列表，enter 切换到另一方案；esc 返回当前方案。
func TestSolutionPickerSwitch(t *testing.T) {
	t.Setenv("PM_CONFIG_ROOT", t.TempDir())
	ws := t.TempDir()
	if _, err := core.CreateProjectWithType("lib1", ws, "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := core.CreateProjectWithType("app1", ws, "go"); err != nil {
		t.Fatal(err)
	}
	mkSol := func(name string, members []core.SolutionMember, deps map[string][]string) *core.SolutionFile {
		sol := &core.SolutionFile{
			Path:           filepath.Join(ws, name+".pmsln"),
			Schema:         core.SolutionSchemaVersion,
			Name:           name,
			Projects:       members,
			Dependencies:   deps,
			Configurations: map[string]core.SolutionConfig{"debug": {BuildMode: core.BuildModeDebug}},
		}
		if err := sol.Save(); err != nil {
			t.Fatal(err)
		}
		if err := core.RegisterSolution(sol.Path); err != nil {
			t.Fatal(err)
		}
		return sol
	}
	sol1 := mkSol("one", []core.SolutionMember{
		{Name: "lib1", Path: "lib1"},
		{Name: "app1", Path: "app1"},
	}, map[string][]string{"app1": {"lib1"}})
	sol2 := mkSol("two", []core.SolutionMember{{Name: "lib1", Path: "lib1"}}, nil)

	m := NewSolutionModel(sol1)
	model, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = model.(SolutionModel)

	model, _ = m.Update(runeMsg("s"))
	m = model.(SolutionModel)
	if !m.pickerOpen {
		t.Fatal("s should open solution picker")
	}
	if len(m.pickerChoices) != 2 {
		t.Fatalf("picker choices = %d, want 2: %+v", len(m.pickerChoices), m.pickerChoices)
	}
	if !strings.Contains(m.View(), "Switch Solution") {
		t.Errorf("picker view should show Switch Solution:\n%s", m.View())
	}

	// 向下选到另一个方案，回车切换（退出当前界面程序）
	model, _ = m.Update(keyMsg(tea.KeyDown))
	m = model.(SolutionModel)
	if m.pickerChoices[m.pickerCursor].path != sol2.Path {
		t.Fatalf("picker selected = %q, want %q", m.pickerChoices[m.pickerCursor].path, sol2.Path)
	}
	model, cmd := m.Update(keyMsg(tea.KeyEnter))
	m = model.(SolutionModel)
	if !isQuit(cmd) {
		t.Errorf("enter in picker should quit current program to switch")
	}
	if m.switchTo != sol2.Path {
		t.Errorf("switchTo = %q, want %q", m.switchTo, sol2.Path)
	}

	// esc 关闭选择列表，停留在当前方案
	m2 := NewSolutionModel(sol1)
	model, _ = m2.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m2 = model.(SolutionModel)
	model, _ = m2.Update(runeMsg("s"))
	m2 = model.(SolutionModel)
	model, _ = m2.Update(keyMsg(tea.KeyEsc))
	m2 = model.(SolutionModel)
	if m2.pickerOpen {
		t.Errorf("esc should close picker")
	}

	// 独立选择器（pm sln tui 无参数且本地无 .pmsln 时）
	pm := newPickerModel()
	model, _ = pm.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	pm = model.(SolutionModel)
	if len(pm.pickerChoices) != 2 {
		t.Fatalf("standalone picker choices = %d, want 2", len(pm.pickerChoices))
	}
	model, cmd = pm.Update(keyMsg(tea.KeyEnter))
	pm = model.(SolutionModel)
	if !isQuit(cmd) || pm.switchTo == "" {
		t.Errorf("standalone picker enter: switchTo=%q cmd=%v", pm.switchTo, cmd)
	}
}

// o 用编辑器打开选中的子项目；O 打开解决方案所在目录。
func TestSolutionModelOpenInEditor(t *testing.T) {
	m, ws := newTestSolutionModel(t)

	binDir, marker := t.TempDir(), filepath.Join(t.TempDir(), "args1.txt")
	writeFakeEditor(t, binDir, "code", marker)
	t.Setenv("PM_EDITOR", "")
	t.Setenv("PATH", binDir)

	// 当前光标默认在启动项目 slnapp
	model, _ := m.Update(runeMsg("o"))
	m = model.(SolutionModel)
	if m.statusType != "success" {
		t.Fatalf("o status = %q/%q, want success", m.statusType, m.statusMsg)
	}
	got := strings.TrimSpace(waitForEditorCall(t, marker))
	if want := filepath.Join(ws, "slnapp"); got != want {
		t.Errorf("o opened %q, want child project %q", got, want)
	}

	// O 打开解决方案所在目录
	marker2 := filepath.Join(t.TempDir(), "args2.txt")
	writeFakeEditor(t, binDir, "code", marker2)
	model, _ = m.Update(runeMsg("O"))
	m = model.(SolutionModel)
	if m.statusType != "success" {
		t.Fatalf("O status = %q/%q, want success", m.statusType, m.statusMsg)
	}
	got = strings.TrimSpace(waitForEditorCall(t, marker2))
	if want := ws; got != want {
		t.Errorf("O opened %q, want solution dir %q", got, want)
	}
}

func TestSolutionModelBuildAndClean(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not installed")
	}
	m, ws := newTestSolutionModel(t)

	// 按 release 配置构建全部成员（拓扑顺序）
	out, err := m.runBuildOrder([]string{"slnlib", "slnapp"}, "release", "")
	if err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "=== Building slnlib [release]") || !strings.Contains(out, "=== Building slnapp [release]") {
		t.Errorf("unexpected build output:\n%s", out)
	}
	for _, name := range []string{"slnlib", "slnapp"} {
		bin := filepath.Join(ws, name, "output", "release", "bin", name)
		if _, err := os.Stat(bin); err != nil {
			t.Errorf("built binary missing for %s: %v", name, err)
		}
	}
	// 配置覆盖仅在内存中，不写回项目配置
	reloaded, err := core.LoadProject(filepath.Join(ws, "slnlib"))
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Config().BuildMode == core.BuildModeRelease {
		t.Errorf("solution config override should not be persisted")
	}

	// 构建默认 debug 后，验证 Enter 的 build+run 后续能启动运行命令
	if out, err := m.runBuildOrder([]string{"slnlib", "slnapp"}, "debug", ""); err != nil {
		t.Fatalf("debug build failed: %v\n%s", err, out)
	}
	model, runCmd := m.Update(slnOperationDoneMsg{action: "Build", target: "slnapp", output: "ok", runAfter: "slnapp"})
	nm := model.(SolutionModel)
	if runCmd == nil || nm.statusType != "info" {
		t.Errorf("after build+run should start run: cmd=%v status=%q/%q", runCmd, nm.statusType, nm.statusMsg)
	}

	// 清理后产物被移除
	out, err = m.runCleanOrder([]string{"slnapp", "slnlib"}, "")
	if err != nil {
		t.Fatalf("clean failed: %v\n%s", err, out)
	}
	bin := filepath.Join(ws, "slnapp", "output", "release", "bin", "slnapp")
	if _, err := os.Stat(bin); !os.IsNotExist(err) {
		t.Errorf("binary should be removed after clean, stat err = %v", err)
	}
}
