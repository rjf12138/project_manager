package tui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rjf12138/project_manager/core"
)

// SolutionModel 是解决方案（.pmsln）专用的独立 TUI 模型。
// 与单项目 MainModel 完全隔离：不读写全局 solution.json，不修改全局活动项目，
// 配置/平台覆盖仅在界面内生效（不写回各项目的 config.json）。
type SolutionModel struct {
	sol     *core.SolutionFile
	members []slnMemberState // 按构建顺序（拓扑序）排列
	order   []string
	startup string

	cursor int
	ready  bool
	width  int
	height int

	configNames []string
	configIdx   int

	platformOptions []string // [0]="" 表示各项目自身默认目标平台
	platformIdx     int

	statusMsg  string
	statusType string
	lastLog    []string

	loading bool
	spinner spinner.Model
	loadMsg string

	// 解决方案选择器 / 切换
	pickerOpen    bool
	pickerCursor  int
	pickerChoices []solutionChoice
	switchTo      string // 选择后需要切换到的 .pmsln 路径
}

type solutionChoice struct {
	path    string
	name    string
	missing bool
}

type slnMemberState struct {
	name        string
	path        string
	proj        *core.Project
	loadErr     error
	buildSystem string
}

type slnOperationDoneMsg struct {
	action   string // Build / Clean
	target   string // 成员名或 all
	output   string
	err      error
	runAfter string // 构建成功后需要接着运行的成员名（enter 默认操作）
}

type slnRunDoneMsg struct {
	target string
	err    error
}

// NewSolutionModel 根据已加载的 .pmsln 创建解决方案界面模型
func NewSolutionModel(sol *core.SolutionFile) SolutionModel {
	sr := spinner.New()
	sr.Spinner = spinner.Dot
	sr.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("#00ADD8"))

	m := SolutionModel{
		sol:         sol,
		configIdx:   -1,
		spinner:     sr,
		startup:     sol.Startup(),
		platformIdx: 0,
	}

	// 可选解决方案配置（排序；优先 debug）
	if len(sol.Configurations) > 0 {
		names := make([]string, 0, len(sol.Configurations))
		for k := range sol.Configurations {
			names = append(names, k)
		}
		sort.Strings(names)
		m.configNames = names
		m.configIdx = 0
		for i, n := range names {
			if n == "debug" {
				m.configIdx = i
				break
			}
		}
	}

	// 加载成员项目（仅读取项目配置，不注册全局状态）
	byName := make(map[string]slnMemberState, len(sol.Projects))
	for _, member := range sol.Projects {
		name := sol.MemberName(member)
		st := slnMemberState{name: name}
		path, err := sol.ResolvePath(name)
		if err != nil {
			st.loadErr = err
		} else {
			st.path = path
			proj, lerr := core.LoadProject(path)
			if lerr != nil {
				st.loadErr = lerr
			} else {
				st.proj = proj
				st.buildSystem = core.BuildSystemOf(proj.Config())
			}
		}
		byName[name] = st
	}

	// 成员按拓扑构建顺序展示
	order, err := sol.BuildOrder()
	if err != nil {
		m.statusMsg = "Invalid solution: " + err.Error()
		m.statusType = "error"
		for _, member := range sol.Projects {
			name := sol.MemberName(member)
			m.members = append(m.members, byName[name])
		}
	} else {
		m.order = order
		for _, name := range order {
			m.members = append(m.members, byName[name])
		}
	}

	// 平台候选：成员声明的 platforms 并集；没有声明时给常见候选
	seen := make(map[string]bool)
	var platforms []string
	for _, st := range m.members {
		if st.proj == nil {
			continue
		}
		for _, p := range st.proj.SupportedPlatforms() {
			if !seen[p] {
				seen[p] = true
				platforms = append(platforms, p)
			}
		}
	}
	if len(platforms) == 0 {
		platforms = []string{
			core.HostPlatform(),
			"windows-amd64", "linux-amd64", "linux-arm64",
			"windows-386", "windows-arm64", "darwin-arm64", "darwin-amd64",
		}
	}
	sort.Strings(platforms)
	m.platformOptions = append([]string{""}, platforms...)

	// 光标默认停在启动项目（与 pm -l 停在活动项目的习惯一致）
	m.cursor = 0
	for i, st := range m.members {
		if st.name == m.startup {
			m.cursor = i
			break
		}
	}
	return m
}

func (m SolutionModel) Init() tea.Cmd {
	return nil
}

func (m SolutionModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.ready = true
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case spinner.TickMsg:
		if !m.loading {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case slnOperationDoneMsg:
		m.loading = false
		m.loadMsg = ""
		if msg.output != "" {
			lines := strings.Split(strings.TrimRight(msg.output, "\n"), "\n")
			m.lastLog = tailLines(lines, 6)
		}
		target := msg.target
		if target == "all" {
			target = "all projects"
		}
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("%s %s failed: %v", msg.action, target, msg.err)
			m.statusType = "error"
			return m, nil
		}
		m.statusMsg = fmt.Sprintf("%s %s completed", msg.action, target)
		m.statusType = "success"
		if msg.runAfter != "" {
			return m.startRun(msg.runAfter)
		}
		return m, nil

	case slnRunDoneMsg:
		if msg.err != nil {
			m.statusMsg = "Run " + msg.target + " failed: " + msg.err.Error()
			m.statusType = "error"
		} else {
			m.statusMsg = "Run " + msg.target + " finished"
			m.statusType = "success"
		}
		return m, nil
	}
	return m, nil
}

func (m SolutionModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		return m, tea.Quit
	}
	if m.loading {
		return m, nil
	}
	if m.pickerOpen {
		return m.handlePickerKey(key)
	}
	switch key {
	case "q", "esc":
		return m, tea.Quit
	case "s":
		m.openPicker()
		return m, nil
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.members)-1 {
			m.cursor++
		}
	case "t":
		m.cycleConfig()
	case "p":
		m.cyclePlatform()
	case "enter":
		return m.startBuildSelectedWithRun(true)
	case "b":
		return m.startBuildSelected()
	case "B":
		return m.startBuildAll()
	case "c":
		return m.startCleanSelected()
	case "C":
		return m.startCleanAll()
	case "r":
		return m.startRun(m.selectedName())
	case "R":
		return m.startRun(m.startup)
	case "o":
		return m.openProjectInEditor()
	case "O":
		return m.openSolutionDirInEditor()
	}
	return m, nil
}

// openProjectInEditor 用编辑器（默认 VS Code）单独打开选中的子项目目录
func (m SolutionModel) openProjectInEditor() (tea.Model, tea.Cmd) {
	name := m.selectedName()
	if name == "" {
		return m, nil
	}
	st, ok := m.memberByName(name)
	if !ok || st.path == "" {
		m.statusMsg = "project path not found: " + name
		m.statusType = "error"
		return m, nil
	}
	if err := openInEditor(st.path); err != nil {
		m.statusMsg = "Open failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}
	m.statusMsg = "Opened " + name + " in editor"
	m.statusType = "success"
	return m, nil
}

// openSolutionDirInEditor 用编辑器（默认 VS Code）打开解决方案文件所在目录
func (m SolutionModel) openSolutionDirInEditor() (tea.Model, tea.Cmd) {
	if m.sol == nil || strings.TrimSpace(m.sol.Path) == "" {
		return m, nil
	}
	dir := filepath.Dir(m.sol.Path)
	if err := openInEditor(dir); err != nil {
		m.statusMsg = "Open failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}
	m.statusMsg = "Opened solution directory in editor"
	m.statusType = "success"
	return m, nil
}

func (m *SolutionModel) cycleConfig() {
	if len(m.configNames) == 0 {
		m.statusMsg = "Solution has no configurations; using project defaults"
		m.statusType = "info"
		return
	}
	m.configIdx = (m.configIdx + 1) % len(m.configNames)
	m.statusMsg = "Solution configuration: " + m.configNames[m.configIdx]
	m.statusType = "info"
}

func (m *SolutionModel) cyclePlatform() {
	if len(m.platformOptions) <= 1 {
		return
	}
	m.platformIdx = (m.platformIdx + 1) % len(m.platformOptions)
	m.statusMsg = "Platform: " + m.platformDisplay()
	m.statusType = "info"
}

func (m SolutionModel) selectedName() string {
	if m.cursor < 0 || m.cursor >= len(m.members) {
		return ""
	}
	return m.members[m.cursor].name
}

func (m SolutionModel) memberByName(name string) (slnMemberState, bool) {
	for _, st := range m.members {
		if st.name == name {
			return st, true
		}
	}
	return slnMemberState{}, false
}

func (m SolutionModel) currentConfig() string {
	if m.configIdx >= 0 && m.configIdx < len(m.configNames) {
		return m.configNames[m.configIdx]
	}
	return ""
}

func (m SolutionModel) selectedPlatform() string {
	if m.platformIdx >= 0 && m.platformIdx < len(m.platformOptions) {
		return m.platformOptions[m.platformIdx]
	}
	return ""
}

func (m SolutionModel) platformDisplay() string {
	if p := m.selectedPlatform(); p != "" {
		return p
	}
	return "(project default)"
}

func (m SolutionModel) startBuildSelected() (tea.Model, tea.Cmd) {
	return m.startBuildSelectedWithRun(false)
}

// startBuildSelectedWithRun 构建选中成员（含依赖）；runAfter 为真时构建成功后运行它
func (m SolutionModel) startBuildSelectedWithRun(runAfter bool) (tea.Model, tea.Cmd) {
	name := m.selectedName()
	if name == "" {
		return m, nil
	}
	order, err := m.sol.BuildOrderFor(name)
	if err != nil {
		m.statusMsg = err.Error()
		m.statusType = "error"
		return m, nil
	}
	m.loading = true
	m.loadMsg = "Building " + name + "..."
	m.lastLog = nil
	cfgName := m.currentConfig()
	platform := m.selectedPlatform()
	runName := ""
	if runAfter {
		runName = name
	}
	return m, tea.Batch(m.spinner.Tick, func() tea.Msg {
		out, berr := m.runBuildOrder(order, cfgName, platform)
		return slnOperationDoneMsg{action: "Build", target: name, output: out, err: berr, runAfter: runName}
	})
}

func (m SolutionModel) startBuildAll() (tea.Model, tea.Cmd) {
	order, err := m.sol.BuildOrder()
	if err != nil {
		m.statusMsg = err.Error()
		m.statusType = "error"
		return m, nil
	}
	m.loading = true
	m.loadMsg = "Building all projects..."
	m.lastLog = nil
	cfgName := m.currentConfig()
	platform := m.selectedPlatform()
	return m, tea.Batch(m.spinner.Tick, func() tea.Msg {
		out, berr := m.runBuildOrder(order, cfgName, platform)
		return slnOperationDoneMsg{action: "Build", target: "all", output: out, err: berr}
	})
}

func (m SolutionModel) startCleanSelected() (tea.Model, tea.Cmd) {
	name := m.selectedName()
	if name == "" {
		return m, nil
	}
	m.loading = true
	m.loadMsg = "Cleaning " + name + "..."
	m.lastLog = nil
	platform := m.selectedPlatform()
	return m, tea.Batch(m.spinner.Tick, func() tea.Msg {
		out, err := m.runCleanOrder([]string{name}, platform)
		return slnOperationDoneMsg{action: "Clean", target: name, output: out, err: err}
	})
}

func (m SolutionModel) startCleanAll() (tea.Model, tea.Cmd) {
	order, err := m.sol.BuildOrder()
	if err != nil {
		m.statusMsg = err.Error()
		m.statusType = "error"
		return m, nil
	}
	rev := make([]string, len(order))
	for i := range order {
		rev[i] = order[len(order)-1-i]
	}
	m.loading = true
	m.loadMsg = "Cleaning all projects..."
	m.lastLog = nil
	platform := m.selectedPlatform()
	return m, tea.Batch(m.spinner.Tick, func() tea.Msg {
		out, err := m.runCleanOrder(rev, platform)
		return slnOperationDoneMsg{action: "Clean", target: "all", output: out, err: err}
	})
}

func (m SolutionModel) runBuildOrder(order []string, cfgName, platformOverride string) (string, error) {
	var buf bytes.Buffer
	for _, name := range order {
		st, ok := m.memberByName(name)
		if !ok || st.proj == nil {
			return buf.String(), fmt.Errorf("project %s is not loaded", name)
		}
		proj := st.proj
		if mode := m.sol.BuildModeFor(name, cfgName); mode != "" {
			proj.SetBuildModeInMemory(mode)
		}
		targetPlatform, err := proj.EffectiveBuildPlatform(platformOverride)
		if err != nil {
			return buf.String(), fmt.Errorf("%s: %w", name, err)
		}
		cfg := proj.Config()
		fmt.Fprintf(&buf, "=== Building %s [%s] (%s) ===\n", cfg.Name, cfg.BuildMode, targetPlatform)
		if err := proj.BuildWithWriterForPlatform(targetPlatform, false, &buf, &buf); err != nil {
			return buf.String(), fmt.Errorf("build %s failed: %w", name, err)
		}
	}
	return buf.String(), nil
}

func (m SolutionModel) runCleanOrder(order []string, platformOverride string) (string, error) {
	var buf bytes.Buffer
	for _, name := range order {
		st, ok := m.memberByName(name)
		if !ok || st.proj == nil {
			return buf.String(), fmt.Errorf("project %s is not loaded", name)
		}
		proj := st.proj
		targetPlatform, err := proj.EffectiveBuildPlatform(platformOverride)
		if err != nil {
			return buf.String(), fmt.Errorf("%s: %w", name, err)
		}
		if err := proj.CleanForPlatform(targetPlatform); err != nil {
			return buf.String(), fmt.Errorf("clean %s failed: %w", name, err)
		}
		fmt.Fprintf(&buf, "Cleaned %s (%s)\n", name, targetPlatform)
	}
	return buf.String(), nil
}

func (m SolutionModel) startRun(name string) (tea.Model, tea.Cmd) {
	if name == "" {
		return m, nil
	}
	if p := m.selectedPlatform(); p != "" && p != core.HostPlatform() {
		m.statusMsg = fmt.Sprintf("Cannot run: platform %s differs from host %s", p, core.HostPlatform())
		m.statusType = "error"
		return m, nil
	}
	st, ok := m.memberByName(name)
	if !ok || st.proj == nil {
		m.statusMsg = "project " + name + " is not loaded"
		m.statusType = "error"
		return m, nil
	}
	proj := st.proj
	if mode := m.sol.BuildModeFor(name, m.currentConfig()); mode != "" {
		proj.SetBuildModeInMemory(mode)
	}
	cmd, err := proj.RunCommand()
	if err != nil {
		m.statusMsg = err.Error()
		m.statusType = "error"
		return m, nil
	}
	m.statusMsg = "Running " + name + "..."
	m.statusType = "info"
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		return slnRunDoneMsg{target: name, err: err}
	})
}

func (m SolutionModel) View() string {
	if !m.ready {
		return "Loading..."
	}
	if m.pickerOpen {
		return m.pickerView()
	}
	if m.loading {
		return lipgloss.NewStyle().Padding(2).Render(
			titleStyle.Render("Solution: "+m.sol.Name) + "\n\n" +
				m.spinner.View() + " " + m.loadMsg)
	}

	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Solution: "+m.sol.Name) + "\n")
	sb.WriteString(dimStyle.Render("  "+m.sol.Path) + "\n\n")

	cfgText := "(project default)"
	if cfg := m.currentConfig(); cfg != "" {
		cfgText = cfg
		if mode := m.sol.BuildModeFor("", cfg); mode != "" {
			cfgText += " → " + string(mode)
		}
	}
	sb.WriteString(fmt.Sprintf("  Config: %s  [t]    Platform: %s  [p]\n", cfgText, m.platformDisplay()))
	if len(m.configNames) > 0 {
		sb.WriteString(dimStyle.Render("  Configurations: "+strings.Join(m.configNames, ", ")) + "\n")
	}
	sb.WriteString("\n")

	if len(m.order) > 0 {
		sb.WriteString(dimStyle.Render("  Build order: "+strings.Join(m.order, " → ")) + "\n\n")
	}

	if len(m.members) == 0 {
		sb.WriteString("  No projects in solution.\n")
	}
	for i, st := range m.members {
		mark := "  "
		if st.name == m.startup {
			mark = "* "
		}
		if st.loadErr != nil {
			line := fmt.Sprintf("%s%s (load failed: %v)", mark, st.name, st.loadErr)
			if i == m.cursor {
				sb.WriteString(cursorStyle.Render(" ▶ "+line) + "\n")
			} else {
				sb.WriteString(errorStyle.Render("   "+line) + "\n")
			}
			continue
		}
		cfg := st.proj.Config()
		line := fmt.Sprintf("%s%s [%s] [%s]  %s", mark, st.name, st.buildSystem, cfg.BuildMode, st.path)
		if deps := m.sol.Dependencies[st.name]; len(deps) > 0 {
			line += "  ← " + strings.Join(deps, ", ")
		}
		switch {
		case i == m.cursor:
			sb.WriteString(cursorStyle.Render(" ▶ "+line) + "\n")
		case st.name == m.startup:
			sb.WriteString(activeStyle.Render("   "+line) + "\n")
		default:
			sb.WriteString(normalStyle.Render("   "+line) + "\n")
		}
	}

	if m.statusMsg != "" {
		sb.WriteString("\n" + statusStyle(m.statusType).Render("• "+m.statusMsg))
	}
	if len(m.lastLog) > 0 {
		sb.WriteString("\n\n" + dimStyle.Render("  Last output:"))
		for _, line := range m.lastLog {
			sb.WriteString("\n" + normalStyle.Render("  "+line))
		}
	}
	sb.WriteString("\n\n" + helpStyle.Render(wrapHelpItems([]string{
		"↑↓ select", "enter build+run", "b build", "B build all",
		"c clean", "C clean all", "r run", "R run startup",
		"t config", "p platform", "s switch solution",
		"o open project", "O open solution dir", "q quit",
	}, m.width-6)))
	return lipgloss.NewStyle().Padding(1, 2).Render(sb.String())
}

// RunSolutionTUI 打开独立的解决方案 TUI。
// 只读写 .pmsln 与成员项目自身的配置/构建产物，不触碰单项目注册表与活动项目。
// 在界面内按 s 选择其它解决方案时会重新启动界面加载新方案。
func RunSolutionTUI(sol *core.SolutionFile) error {
	for {
		m := NewSolutionModel(sol)
		p := tea.NewProgram(m, tea.WithAltScreen())
		final, err := p.Run()
		if err != nil {
			return err
		}
		mm, ok := final.(SolutionModel)
		if !ok || mm.switchTo == "" {
			return nil
		}
		next, err := core.LoadSolutionFile(mm.switchTo)
		if err != nil {
			return err
		}
		if err := next.Validate(); err != nil {
			return err
		}
		_ = core.RegisterSolution(next.Path)
		sol = next
	}
}

// handlePickerKey 处理解决方案选择列表中的按键
func (m SolutionModel) handlePickerKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "q":
		if m.sol == nil {
			return m, tea.Quit
		}
		m.pickerOpen = false
		m.statusMsg = ""
		m.statusType = ""
	case "up", "k":
		if m.pickerCursor > 0 {
			m.pickerCursor--
		}
	case "down", "j":
		if m.pickerCursor < len(m.pickerChoices)-1 {
			m.pickerCursor++
		}
	case "enter":
		if m.pickerCursor < 0 || m.pickerCursor >= len(m.pickerChoices) {
			return m, nil
		}
		choice := m.pickerChoices[m.pickerCursor]
		sol, err := core.LoadSolutionFile(choice.path)
		if err != nil {
			m.statusMsg = "Load failed: " + err.Error()
			m.statusType = "error"
			return m, nil
		}
		if err := sol.Validate(); err != nil {
			m.statusMsg = "Invalid solution: " + err.Error()
			m.statusType = "error"
			return m, nil
		}
		_ = core.RegisterSolution(sol.Path)
		if m.sol != nil && sol.Path == m.sol.Path {
			m.pickerOpen = false
			return m, nil
		}
		m.switchTo = sol.Path
		return m, tea.Quit
	case "d":
		if m.pickerCursor < 0 || m.pickerCursor >= len(m.pickerChoices) {
			return m, nil
		}
		choice := m.pickerChoices[m.pickerCursor]
		if m.sol != nil && choice.path == m.sol.Path {
			m.statusMsg = "Cannot remove current solution"
			m.statusType = "error"
			return m, nil
		}
		reg := core.LoadSolutionRegistry()
		reg.Remove(choice.path)
		_ = reg.Save()
		cur := ""
		if m.sol != nil {
			cur = m.sol.Path
		}
		m.pickerChoices = loadSolutionChoices(cur)
		if m.pickerCursor >= len(m.pickerChoices) && m.pickerCursor > 0 {
			m.pickerCursor = len(m.pickerChoices) - 1
		}
		m.statusMsg = "Removed from recent list: " + choice.name
		m.statusType = "info"
	}
	return m, nil
}

func (m *SolutionModel) openPicker() {
	cur := ""
	if m.sol != nil {
		cur = m.sol.Path
	}
	m.pickerChoices = loadSolutionChoices(cur)
	m.pickerOpen = true
	m.pickerCursor = 0
	for i, c := range m.pickerChoices {
		if c.path == cur {
			m.pickerCursor = i
			break
		}
	}
	m.statusMsg = ""
	m.statusType = ""
}

func (m SolutionModel) pickerView() string {
	title := "Solutions"
	if m.sol != nil {
		title = "Switch Solution"
	}
	var sb strings.Builder
	sb.WriteString(titleStyle.Render(title) + "\n\n")

	if len(m.pickerChoices) == 0 {
		sb.WriteString(dimStyle.Render("  No remembered solutions.\n"))
		sb.WriteString(dimStyle.Render("  Run 'pm sln init <name>' or 'pm sln tui <file>' to add one.\n"))
	} else {
		for i, c := range m.pickerChoices {
			mark := "  "
			extra := ""
			if m.sol != nil && c.path == m.sol.Path {
				mark = "* "
				extra = "  (current)"
			}
			if c.missing {
				extra = "  (missing)"
			}
			line := fmt.Sprintf("%s%s  %s%s", mark, c.name, c.path, extra)
			switch {
			case i == m.pickerCursor:
				sb.WriteString(cursorStyle.Render(" ▶ "+line) + "\n")
			case c.missing:
				sb.WriteString(errorStyle.Render("   "+line) + "\n")
			default:
				sb.WriteString(normalStyle.Render("   "+line) + "\n")
			}
		}
	}
	if m.statusMsg != "" {
		sb.WriteString("\n" + statusStyle(m.statusType).Render("• "+m.statusMsg))
	}
	hint := "↑↓ select • enter open • d remove from list • esc back"
	if m.sol == nil {
		hint = "↑↓ select • enter open • d remove from list • q quit"
	}
	sb.WriteString("\n\n" + helpStyle.Render(hint))
	return lipgloss.NewStyle().Padding(1, 2).Render(sb.String())
}

// loadSolutionChoices 返回选择器中的解决方案列表：当前方案置顶 + 最近使用记录（去重）
func loadSolutionChoices(current string) []solutionChoice {
	reg := core.LoadSolutionRegistry()
	seen := make(map[string]bool)
	var paths []string
	if current != "" {
		paths = append(paths, current)
		seen[current] = true
	}
	for _, p := range reg.Solutions {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		paths = append(paths, p)
	}

	out := make([]solutionChoice, 0, len(paths))
	for _, p := range paths {
		c := solutionChoice{
			path: p,
			name: strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)),
		}
		if loaded, err := core.LoadSolutionFile(p); err == nil && strings.TrimSpace(loaded.Name) != "" {
			c.name = loaded.Name
		}
		if _, err := os.Stat(p); err != nil {
			c.missing = true
		}
		out = append(out, c)
	}
	return out
}

func newPickerModel() SolutionModel {
	sr := spinner.New()
	sr.Spinner = spinner.Dot
	sr.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("#00ADD8"))
	m := SolutionModel{configIdx: -1, spinner: sr}
	m.openPicker()
	return m
}

// RunSolutionPicker 打开已记住的解决方案选择列表，返回选中的解决方案（取消返回 nil）
func RunSolutionPicker() (*core.SolutionFile, error) {
	m := newPickerModel()
	p := tea.NewProgram(m, tea.WithAltScreen())
	final, err := p.Run()
	if err != nil {
		return nil, err
	}
	mm, ok := final.(SolutionModel)
	if !ok || mm.switchTo == "" {
		return nil, nil
	}
	return core.LoadSolutionFile(mm.switchTo)
}

// wrapHelpItems 按键提示列表按可用宽度自动换行（以 " • " 连接），避免长帮助行被终端截断
func wrapHelpItems(items []string, width int) string {
	if width <= 0 {
		width = 80
	}
	var lines []string
	cur := ""
	for _, it := range items {
		if cur == "" {
			cur = it
			continue
		}
		if len([]rune(cur))+len([]rune(it))+3 > width {
			lines = append(lines, cur)
			cur = it
			continue
		}
		cur += " • " + it
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return strings.Join(lines, "\n")
}

func tailLines(lines []string, max int) []string {
	if max <= 0 || len(lines) <= max {
		return lines
	}
	out := make([]string, max)
	copy(out, lines[len(lines)-max:])
	return out
}
