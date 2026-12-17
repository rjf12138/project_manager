package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rjf12138/project_manager/core"
)

var (
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00ADD8")).Padding(0, 1)
	activeStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#00FF00"))
	dimStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888"))
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF0000"))
	successStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#00FF00"))
	helpStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	cursorStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#000000")).Background(lipgloss.Color("#00ADD8")).Bold(true).Padding(0, 1)
	selectedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD700")).Bold(true)
	normalStyle   = lipgloss.NewStyle().Padding(0, 1)
)

type Page int

const (
	PageMainMenu Page = iota
	PageCreateProject
	PageLoadProject
	PageBuild
	PageBuildLog
	PageConfig
	PageList
	PageDepsEdit
	PageLibDirsEdit
	PageIncDirsEdit
	PageSrcDirsEdit
	PageDepsList    // 已安装依赖列表
	PagePkgList     // 本地仓库包列表（用于安装，默认按包名聚合）
	PagePkgVersions // 某个包的版本列表
	PageCfgEdit     // 通用配置子页面（列表编辑 / 单值编辑）
)

// 配置页各行下标（与 C++ 项目 configRows() 的行顺序一一对应）
const (
	configRowName = iota
	configRowVersion
	configRowPath
	configRowBuildMode
	configRowTargetPlatform
	configRowPlatforms
	configRowToolchains
	configRowGenerateType
	configRowCXXStandard
	configRowExtraFlags
	configRowMainFile
	configRowDependencies
	configRowLibs
	configRowLibDirs
	configRowIncDirs
	configRowSrcDirs
	configRowCount
)

// configRow 配置页的一行：显示文本与回车动作
type configRow struct {
	line   string
	action string // deps / libs / lib_dirs / inc_dirs / src_dirs / platforms / toolchains / go_*
}

// configRows 根据项目类型生成配置页行列表。
// C++ 项目的行顺序与 configRow* 常量保持一致。
func (m MainModel) configRows() []configRow {
	cfg := m.editingCfg
	platformRows := []configRow{
		{line: fmt.Sprintf("Target Platform: %s  [p]", platformDisplay(cfg))},
		{line: fmt.Sprintf("Platforms:     %v  [enter]", normalizedPlatforms(cfg.Platforms)), action: "platforms"},
	}
	if core.BuildSystemOf(cfg) == "go" {
		opts := goOptionValues(cfg)
		moduleDir := strings.TrimSpace(opts.ModuleDir)
		if moduleDir == "" {
			moduleDir = "."
		}
		entry := strings.TrimSpace(opts.Entry)
		if entry == "" {
			entry = "."
		}
		tags := "(none)"
		if len(opts.BuildTags) > 0 {
			tags = strings.Join(opts.BuildTags, ",")
		}
		ldflags := "(none)"
		if strings.TrimSpace(opts.LDFlags) != "" {
			ldflags = strings.TrimSpace(opts.LDFlags)
		}
		extra := "(none)"
		if len(opts.ExtraArgs) > 0 {
			extra = strings.Join(opts.ExtraArgs, " ")
		}
		rows := []configRow{
			{line: fmt.Sprintf("Name:          %s", cfg.Name)},
			{line: fmt.Sprintf("Version:       %s", cfg.Version)},
			{line: fmt.Sprintf("Path:          %s", cfg.Path)},
			{line: fmt.Sprintf("Build Mode:    %s  [b]", cfg.BuildMode)},
		}
		rows = append(rows, platformRows...)
		rows = append(rows,
			configRow{line: fmt.Sprintf("Go Module Dir: %s  [enter]", moduleDir), action: "go_module_dir"},
			configRow{line: fmt.Sprintf("Go Entry:      %s  [enter]", entry), action: "go_entry"},
			configRow{line: fmt.Sprintf("Build Tags:    %s  [enter]", tags), action: "go_tags"},
			configRow{line: fmt.Sprintf("Go LDFlags:    %s  [enter]", ldflags), action: "go_ldflags"},
			configRow{line: fmt.Sprintf("Go Extra Args: %s  [enter]", extra), action: "go_extra_args"},
			configRow{line: fmt.Sprintf("Main File:     %s  [f]", cfg.MainFile)},
		)
		return rows
	}
	rows := []configRow{
		{line: fmt.Sprintf("Name:          %s", cfg.Name)},
		{line: fmt.Sprintf("Version:       %s", cfg.Version)},
		{line: fmt.Sprintf("Path:          %s", cfg.Path)},
		{line: fmt.Sprintf("Build Mode:    %s  [b]", cfg.BuildMode)},
	}
	rows = append(rows, platformRows...)
	rows = append(rows,
		configRow{line: fmt.Sprintf("Toolchains:    %s  [enter]", toolchainsDisplay(cfg)), action: "toolchains"},
		configRow{line: fmt.Sprintf("Generate Type: %s  [g]", cfg.GenerateType)},
		configRow{line: fmt.Sprintf("C++ Standard:  C++%d", cfg.CXXStandard)},
		configRow{line: fmt.Sprintf("Extra Flags:   %v  [enter]", extraFlagsOf(cfg)), action: "extra_flags"},
		configRow{line: fmt.Sprintf("Main File:     %s  [f]", cfg.MainFile)},
		configRow{line: fmt.Sprintf("Dependencies:  %d installed  [enter]", len(cfg.Dependencies)), action: "deps"},
		configRow{line: fmt.Sprintf("Libraries:     %v  [enter]", cfg.LegacyDeps.Libs), action: "libs"},
		configRow{line: fmt.Sprintf("Lib Dirs:      %v  [enter]", cfg.LegacyDeps.LibDirs), action: "lib_dirs"},
		configRow{line: fmt.Sprintf("Include Dirs:  %v  [enter]", cfg.LegacyDeps.IncDirs), action: "inc_dirs"},
		configRow{line: fmt.Sprintf("Source Dirs:   %v  [enter]", cfg.SourceDirs), action: "src_dirs"},
	)
	return rows
}

type MainModel struct {
	solution *core.Solution
	pm       *core.PackageManager
	page     Page
	ready    bool

	width  int
	height int

	directMode bool // 直接模式：-l/-cfg 进入时 q/esc 直接退出

	spinner spinner.Model
	loading bool
	loadMsg string

	inputs     []textinput.Model
	loadInput  textinput.Model
	focusIndex int

	cursor int // 用于主菜单和各页面的上下选择

	statusMsg  string
	statusType string

	editingCfg    core.ProjectConfig
	cfgModified   bool
	cfgEditMode   string // "libs", "lib_dirs", "inc_dirs", "src_dirs"
	cfgEditCursor int
	cfgEditFocus  int
	cfgEditValue  string // 直接存储输入值，不用 textinput
	cfgEditRunes  []rune // 输入模式的字符缓冲，保证多字节字符可正确删除

	buildLog  []string
	logOffset int

	depsCursor      int                   // 依赖列表游标
	pkgCursor       int                   // 仓库包列表游标（主页面为包，版本页为版本）
	repoSummaries   []core.PackageSummary // 按包名聚合的仓库视图
	repoPkgs        []core.PackageInfo    // 当前展开/展开过的版本清单
	pkgVersionOwner string                // 版本页对应的包名
	pkgParentCursor int                   // 从包列表进入版本页前的游标

	// openInEditorPath 记录退出 TUI 后要用编辑器打开的项目路径（pm -l 回车选择时设置）
	openInEditorPath string
}

type buildDoneMsg struct {
	err error
	log string
}

type runDoneMsg struct{ err error }

func NewMainModel(s *core.Solution) MainModel {
	inputs := make([]textinput.Model, 2)
	for i := range inputs {
		t := textinput.New()
		t.CharLimit = 128
		switch i {
		case 0:
			t.Placeholder = "Project name"
			t.Focus()
		case 1:
			t.Placeholder = "Parent directory (default: .)"
			t.SetValue(".")
		}
		inputs[i] = t
	}

	sr := spinner.New()
	sr.Spinner = spinner.Dot
	sr.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("#00ADD8"))

	li := textinput.New()
	li.CharLimit = 256
	li.Placeholder = "Project path (e.g. ~/work/myapp)"

	pm := core.NewPackageManager()
	_ = pm.Init() // 失败时不阻塞界面，实际操作时会再次报错
	if dir, err := core.MaterializeBuiltin(); err == nil && dir != "" {
		pm.SetBuiltinDir(dir)
	}

	return MainModel{
		solution:   s,
		pm:         pm,
		page:       PageMainMenu,
		spinner:    sr,
		inputs:     inputs,
		loadInput:  li,
		focusIndex: 0,
	}
}

func (m MainModel) Init() tea.Cmd {
	return nil
}

func (m MainModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.ready = true
		m.width = msg.Width
		m.height = msg.Height
		if w := msg.Width - 16; w > 10 {
			m.loadInput.Width = w
			for i := range m.inputs {
				m.inputs[i].Width = w
			}
		}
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

	case buildDoneMsg:
		m.loading = false
		m.page = PageBuildLog
		m.buildLog = strings.Split(strings.TrimRight(msg.log, "\n"), "\n")
		if len(m.buildLog) == 1 && m.buildLog[0] == "" {
			m.buildLog = nil
		}
		m.logOffset = 0
		if msg.err != nil {
			m.statusMsg = "Build failed: " + msg.err.Error()
			m.statusType = "error"
			m.gotoLogTail()
		} else {
			m.statusMsg = "Build completed!"
			m.statusType = "success"
			m.gotoLogTail()
		}
		return m, nil

	case runDoneMsg:
		if msg.err != nil {
			m.statusMsg = "Run finished with error: " + msg.err.Error()
			m.statusType = "error"
		} else {
			m.statusMsg = "Run finished"
			m.statusType = "success"
		}
		m.page = PageMainMenu
		return m, nil
	}

	return m, nil
}

func (m MainModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// 全局：ctrl+c 永远可退出（包括正在输入内容时）
	if key == "ctrl+c" {
		return m, tea.Quit
	}

	// 列表项的内联输入模式
	if m.cfgEditFocus == 1 {
		return m.handleCfgEditInput(msg)
	}

	// 页面级的输入控件优先处理
	switch m.page {
	case PageCreateProject, PageLoadProject:
		return m.handleFormKey(msg)
	case PageDepsEdit, PageLibDirsEdit, PageIncDirsEdit, PageSrcDirsEdit, PageCfgEdit:
		return m.handleCfgEditKey(msg)
	case PageDepsList:
		return m.handleDepsListKey(key)
	case PagePkgList:
		return m.handlePkgListKey(key)
	case PagePkgVersions:
		return m.handlePkgVersionsKey(key)
	case PageBuildLog:
		return m.handleBuildLogKey(key)
	}

	// 主菜单按 q 直接退出
	if key == "q" && m.page == PageMainMenu {
		return m, tea.Quit
	}

	// 其他页面 q / esc 返回上一层；直接模式下直接退出
	if key == "q" || key == "esc" {
		if m.directMode {
			return m, tea.Quit
		}
		if m.page != PageMainMenu {
			m.page = PageMainMenu
			m.statusMsg = ""
			m.statusType = ""
			m.cursor = 0
		}
		return m, nil
	}

	// 全局：上下键移动光标
	if key == "up" {
		if m.cursor > 0 {
			m.cursor--
		}
		return m, nil
	}
	if key == "down" {
		maxLen := m.getMenuLength()
		if m.cursor < maxLen-1 {
			m.cursor++
		}
		return m, nil
	}

	// 全局：回车触发操作
	if key == "enter" {
		return m.handleEnter()
	}

	if m.page == PageConfig {
		return m.handleConfigShortcut(key)
	}
	if m.page == PageBuild {
		return m.handleBuildShortcut(key)
	}

	return m, nil
}

// ===================== 表单输入页（新建 / 加载项目） =====================

func (m MainModel) handleFormKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if key == "esc" {
		m.page = PageMainMenu
		m.statusMsg = ""
		m.statusType = ""
		return m, nil
	}

	if m.page == PageLoadProject {
		if key == "enter" {
			return m.submitLoad()
		}
		var cmd tea.Cmd
		m.loadInput, cmd = m.loadInput.Update(msg)
		return m, cmd
	}

	// PageCreateProject
	if key == "up" || key == "down" || key == "tab" || key == "shift+tab" {
		if key == "up" || key == "shift+tab" {
			m.focusIndex--
		} else {
			m.focusIndex++
		}
		if m.focusIndex < 0 {
			m.focusIndex = 0
		}
		if m.focusIndex > 1 {
			m.focusIndex = 1
		}
		for i := 0; i < 2; i++ {
			if i == m.focusIndex {
				m.inputs[i].Focus()
			} else {
				m.inputs[i].Blur()
			}
		}
		return m, nil
	}
	if key == "enter" {
		return m.submitCreate()
	}
	// 其他按键传递给 textinput
	var cmds []tea.Cmd
	for i := range m.inputs {
		var cmd tea.Cmd
		m.inputs[i], cmd = m.inputs[i].Update(msg)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

func (m MainModel) submitCreate() (tea.Model, tea.Cmd) {
	name := strings.TrimSpace(m.inputs[0].Value())
	parentPath := strings.TrimSpace(m.inputs[1].Value())
	if name == "" {
		m.statusMsg = "Project name required"
		m.statusType = "error"
		return m, nil
	}
	if parentPath == "" {
		parentPath = "."
	}

	fullPath, err := core.CreateProject(name, parentPath)
	if err != nil {
		m.statusMsg = "Failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}
	if err := m.solution.LoadProject(fullPath); err != nil {
		m.statusMsg = "Created but failed to load: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	m.inputs[0].SetValue("")
	m.inputs[1].SetValue(".")
	m.focusIndex = 0
	m.inputs[0].Focus()
	m.inputs[1].Blur()
	m.statusMsg = "Created: " + name
	m.statusType = "success"
	m.page = PageMainMenu
	m.cursor = 0
	return m, nil
}

// isPMProjectDir 判断目录是否为 pm 项目：
// 当前格式为 <dir>/.pmconfig/config.json；同时兼容早期单文件 .pmconfig
// 与旧版 <dir>/config/.pmproject。
func isPMProjectDir(dir string) bool {
	candidates := []string{
		filepath.Join(dir, core.ConfigDirName, core.ConfigFileName),
		filepath.Join(dir, core.ConfigDirName), // 早期单文件格式
		filepath.Join(dir, "config", core.LegacyConfigFileName),
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

func (m MainModel) submitLoad() (tea.Model, tea.Cmd) {
	raw := strings.TrimSpace(m.loadInput.Value())
	if raw == "" {
		m.statusMsg = "Project path required"
		m.statusType = "error"
		return m, nil
	}

	if raw == "~" || strings.HasPrefix(raw, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if raw == "~" {
				raw = home
			} else {
				raw = filepath.Join(home, raw[2:])
			}
		}
	}

	abs, err := filepath.Abs(raw)
	if err != nil {
		m.statusMsg = "Failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		m.statusMsg = "Directory not found: " + abs
		m.statusType = "error"
		return m, nil
	}
	if !isPMProjectDir(abs) {
		m.statusMsg = "Not a pm project (.pmconfig/config.json missing): " + abs
		m.statusType = "error"
		return m, nil
	}
	if err := m.solution.LoadProject(abs); err != nil {
		m.statusMsg = "Failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	m.loadInput.SetValue("")
	m.statusMsg = "Loaded: " + m.solution.ProjectNameFromPath(abs)
	m.statusType = "success"
	m.page = PageMainMenu
	m.cursor = 0
	return m, nil
}

// ===================== 构建日志页 =====================

// logPageSize 日志页可见行数
func (m MainModel) logPageSize() int {
	h := 18
	if m.height > 0 {
		h = m.height - 12
		if h < 5 {
			h = 5
		}
		if h > 60 {
			h = 60
		}
	}
	return h
}

func (m MainModel) maxLogOffset() int {
	if len(m.buildLog) <= m.logPageSize() {
		return 0
	}
	return len(m.buildLog) - m.logPageSize()
}

func (m *MainModel) gotoLogTail() {
	m.logOffset = m.maxLogOffset()
}

func (m MainModel) handleBuildLogKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up", "k":
		if m.logOffset > 0 {
			m.logOffset--
		}
	case "down", "j":
		if m.logOffset < m.maxLogOffset() {
			m.logOffset++
		}
	case "pgup":
		m.logOffset -= m.logPageSize() / 2
		if m.logOffset < 0 {
			m.logOffset = 0
		}
	case "pgdown":
		m.logOffset += m.logPageSize() / 2
		if m.logOffset > m.maxLogOffset() {
			m.logOffset = m.maxLogOffset()
		}
	case "home", "g":
		m.logOffset = 0
	case "end", "G":
		m.gotoLogTail()
	case "esc", "q":
		if m.directMode {
			return m, tea.Quit
		}
		m.page = PageBuild
		m.cursor = 0
	}
	return m, nil
}

func (m MainModel) getMenuLength() int {
	switch m.page {
	case PageMainMenu:
		n := 2 // load + create
		if m.solution.Size() > 0 {
			n += 6 // build, rebuild, run, config, clean, list
		}
		n += 1 // quit
		return n
	case PageConfig:
		return len(m.configRows())
	case PageBuild:
		return 4
	case PageList:
		return m.solution.Size()
	default:
		return 1
	}
}

func (m MainModel) handleEnter() (tea.Model, tea.Cmd) {
	switch m.page {
	case PageMainMenu:
		return m.activateMainMenuItem()
	case PageBuild:
		return m.activateBuildItem()
	case PageList:
		return m.activateListItem()
	case PageConfig:
		return m.handleConfigEnter()
	default:
		return m, nil
	}
}

// ===================== Main Menu =====================

func (m MainModel) activateMainMenuItem() (tea.Model, tea.Cmd) {
	idx := m.cursor
	if m.solution.Size() == 0 {
		switch idx {
		case 0:
			m.page = PageLoadProject
			m.loadInput.SetValue("")
			m.loadInput.Focus()
			m.statusMsg = ""
			m.statusType = ""
			return m, textinput.Blink
		case 1:
			m.page = PageCreateProject
			m.inputs[0].SetValue("")
			m.inputs[1].SetValue(".")
			m.focusIndex = 0
			m.inputs[0].Focus()
			m.inputs[1].Blur()
			return m, textinput.Blink
		case 2:
			return m, tea.Quit
		}
	} else {
		switch idx {
		case 0:
			m.page = PageLoadProject
			m.loadInput.SetValue("")
			m.loadInput.Focus()
			m.statusMsg = ""
			m.statusType = ""
			return m, textinput.Blink
		case 1:
			m.page = PageCreateProject
			m.inputs[0].SetValue("")
			m.inputs[1].SetValue(".")
			m.focusIndex = 0
			m.inputs[0].Focus()
			m.inputs[1].Blur()
			return m, textinput.Blink
		case 2:
			active := m.solution.ActiveProject()
			if active != nil {
				m.page = PageBuild
				m.cursor = 0
			}
		case 3:
			active := m.solution.ActiveProject()
			if active != nil {
				return m.startBuild(active, true, "Rebuilding...")
			}
		case 4:
			active := m.solution.ActiveProject()
			if active != nil {
				return m.startRun(active)
			}
		case 5:
			active := m.solution.ActiveProject()
			if active != nil {
				m.page = PageConfig
				m.editingCfg = active.Config()
				m.cfgModified = false
				m.cursor = 0
			}
		case 6:
			active := m.solution.ActiveProject()
			if active != nil {
				if err := active.Clean(); err != nil {
					m.statusMsg = "Clean failed: " + err.Error()
					m.statusType = "error"
				} else {
					m.statusMsg = "Clean completed"
					m.statusType = "success"
				}
			}
		case 7:
			m.page = PageList
			m.cursor = m.listCursorForActive()
		case 8:
			return m, tea.Quit
		}
	}
	return m, nil
}

// startBuild 启动异步构建，同时驱动 spinner 动画
func (m MainModel) startBuild(proj *core.Project, rebuild bool, msg string) (tea.Model, tea.Cmd) {
	m.loading = true
	m.loadMsg = msg
	return m, tea.Batch(m.runBuild(proj, rebuild), m.spinner.Tick)
}

// startRun 把终端交给被运行的程序（tea.ExecProcess），退出后自动恢复界面
func (m MainModel) startRun(proj *core.Project) (tea.Model, tea.Cmd) {
	cmd, err := proj.RunCommand()
	if err != nil {
		m.statusMsg = err.Error()
		m.statusType = "error"
		return m, nil
	}
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		return runDoneMsg{err: err}
	})
}

// ===================== Build =====================

func (m MainModel) activateBuildItem() (tea.Model, tea.Cmd) {
	active := m.solution.ActiveProject()
	if active == nil {
		m.page = PageMainMenu
		return m, nil
	}
	switch m.cursor {
	case 0:
		return m.startBuild(active, false, "Building...")
	case 1:
		return m.startBuild(active, true, "Rebuilding...")
	case 2:
		cfg := active.Config()
		cfg.BuildMode = core.BuildModeDebug
		if err := active.SaveConfig(cfg); err != nil {
			m.statusMsg = "Save failed: " + err.Error()
			m.statusType = "error"
			return m, nil
		}
		m.statusMsg = "Mode: debug"
		m.statusType = "info"
	case 3:
		cfg := active.Config()
		cfg.BuildMode = core.BuildModeRelease
		if err := active.SaveConfig(cfg); err != nil {
			m.statusMsg = "Save failed: " + err.Error()
			m.statusType = "error"
			return m, nil
		}
		m.statusMsg = "Mode: release"
		m.statusType = "info"
	}
	return m, nil
}

func (m MainModel) handleBuildShortcut(key string) (tea.Model, tea.Cmd) {
	active := m.solution.ActiveProject()
	if active == nil {
		m.page = PageMainMenu
		return m, nil
	}
	switch key {
	case "d":
		m.cursor = 2
		return m.activateBuildItem()
	case "r":
		m.cursor = 3
		return m.activateBuildItem()
	case "l":
		if len(m.buildLog) > 0 {
			m.page = PageBuildLog
			m.logOffset = 0
		} else {
			m.statusMsg = "No build log yet"
			m.statusType = "info"
		}
	}
	return m, nil
}

func (m MainModel) runBuild(proj *core.Project, rebuild bool) tea.Cmd {
	return func() tea.Msg {
		log, err := proj.BuildCapture(rebuild)
		return buildDoneMsg{err: err, log: log}
	}
}

// ===================== Project List =====================

// listCursorForActive 返回当前活动项目在项目列表中的游标位置，
// 没有活动项目或找不到时回退到第一项。
func (m MainModel) listCursorForActive() int {
	activePath := m.solution.ActiveProjectPath()
	if activePath == "" {
		return 0
	}
	for i, p := range m.solution.ProjectPaths() {
		if p == activePath {
			return i
		}
	}
	return 0
}

func (m MainModel) activateListItem() (tea.Model, tea.Cmd) {
	paths := m.solution.ProjectPaths()
	if m.cursor >= len(paths) {
		return m, nil
	}
	selected := paths[m.cursor]
	m.solution.SetActiveProject(selected)
	if m.directMode {
		// pm -l 直接模式：切换活动项目后退出，并由 RunProjectList 用编辑器打开
		m.openInEditorPath = selected
		return m, tea.Quit
	}
	m.page = PageMainMenu
	m.cursor = 0
	m.statusMsg = "Switched to: " + m.solution.ProjectNameFromPath(selected)
	m.statusType = "success"
	return m, nil
}

func (m MainModel) handleConfigShortcut(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "b":
		m.editingCfg.BuildMode = toggleBuildMode(m.editingCfg.BuildMode)
		m.cfgModified = true
	case "p":
		choices := platformChoices(m.editingCfg)
		if len(choices) == 0 {
			return m, nil
		}
		current := core.HostPlatform()
		if raw := strings.TrimSpace(m.editingCfg.TargetPlatform); raw != "" {
			if norm, err := core.NormalizePlatform(raw); err == nil {
				current = norm
			} else {
				current = raw
			}
		}
		idx := -1
		for i, c := range choices {
			if c == current {
				idx = i
				break
			}
		}
		next := choices[0]
		if idx >= 0 {
			next = choices[(idx+1)%len(choices)]
		}
		m.editingCfg.TargetPlatform = next
		// 未声明 platforms 时，选择跨平台目标会把宿主平台与目标平台写入 platforms，
		// 从而启用按平台分层的输出/依赖目录。
		if len(m.editingCfg.Platforms) == 0 && next != core.HostPlatform() {
			m.editingCfg.Platforms = dedupeStrings([]string{core.HostPlatform(), next})
		}
		m.cfgModified = true
		m.statusMsg = "Target platform: " + next
		m.statusType = "info"
	case "g":
		if core.BuildSystemOf(m.editingCfg) == "go" {
			return m, nil
		}
		m.editingCfg.GenerateType = cycleGenerateType(m.editingCfg.GenerateType)
		m.cfgModified = true
	case "f":
		active := m.solution.ActiveProject()
		if active != nil {
			files, _ := active.ScanMainFiles()
			found := false
			for i, f := range files {
				if f == m.editingCfg.MainFile {
					m.editingCfg.MainFile = files[(i+1)%len(files)]
					m.cfgModified = true
					found = true
					break
				}
			}
			if !found && len(files) > 0 {
				m.editingCfg.MainFile = files[0]
				m.cfgModified = true
			}
		}
	case "s":
		active := m.solution.ActiveProject()
		if active != nil && m.cfgModified {
			if err := active.SaveConfig(m.editingCfg); err != nil {
				m.statusMsg = "Save failed: " + err.Error()
				m.statusType = "error"
				return m, nil
			}
			m.statusMsg = "Config saved"
			m.statusType = "success"
			m.cfgModified = false
		}
		m.page = PageMainMenu
	case "c":
		m.page = PageMainMenu
		// 回车进入各项的编辑子页面
	case "enter":
		return m.handleConfigEnter()
	}
	return m, nil
}

func (m MainModel) handleConfigEnter() (tea.Model, tea.Cmd) {
	rows := m.configRows()
	if m.cursor < 0 || m.cursor >= len(rows) {
		return m, nil
	}
	switch rows[m.cursor].action {
	case "deps":
		return m.enterDepsList()
	case "libs":
		m.page = PageDepsEdit
		m.cfgEditMode = "libs"
		m.cfgEditCursor = 0
		return m, nil
	case "lib_dirs":
		m.page = PageLibDirsEdit
		m.cfgEditMode = "lib_dirs"
		m.cfgEditCursor = 0
		return m, nil
	case "inc_dirs":
		m.page = PageIncDirsEdit
		m.cfgEditMode = "inc_dirs"
		m.cfgEditCursor = 0
		return m, nil
	case "src_dirs":
		m.page = PageSrcDirsEdit
		m.cfgEditMode = "src_dirs"
		m.cfgEditCursor = 0
		return m, nil
	case "platforms":
		m.page = PageCfgEdit
		m.cfgEditMode = "platforms"
		m.cfgEditCursor = 0
		return m, nil
	case "extra_flags":
		m.page = PageCfgEdit
		m.cfgEditMode = "extra_flags"
		m.cfgEditCursor = 0
		return m, nil
	case "toolchains":
		m.page = PageCfgEdit
		m.cfgEditMode = "toolchains"
		m.cfgEditCursor = 0
		return m, nil
	case "go_tags":
		m.page = PageCfgEdit
		m.cfgEditMode = "go_tags"
		m.cfgEditCursor = 0
		return m, nil
	case "go_extra_args":
		m.page = PageCfgEdit
		m.cfgEditMode = "go_extra_args"
		m.cfgEditCursor = 0
		return m, nil
	case "go_module_dir":
		return m.startScalarEdit("go_module_dir")
	case "go_entry":
		return m.startScalarEdit("go_entry")
	case "go_ldflags":
		return m.startScalarEdit("go_ldflags")
	default:
		return m, nil
	}
}

// ===================== 依赖管理：依赖列表 / 安装包 =====================

// enterDepsList 进入依赖列表页
func (m MainModel) enterDepsList() (tea.Model, tea.Cmd) {
	m.page = PageDepsList
	m.depsCursor = 0
	m.statusMsg = ""
	m.statusType = ""
	return m, nil
}

// enterPkgList 加载本地仓库的包并进入安装页（默认按包名聚合）
func (m MainModel) enterPkgList() (tea.Model, tea.Cmd) {
	summaries, err := m.pm.ListPackageSummaries()
	if err != nil {
		m.statusMsg = "Read repository failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	m.repoSummaries = summaries
	m.repoPkgs = m.repoPkgs[:0]
	for _, s := range summaries {
		m.repoPkgs = append(m.repoPkgs, s.Versions...)
	}
	m.pkgCursor = 0
	m.pkgVersionOwner = ""
	m.statusMsg = ""
	m.statusType = ""
	m.page = PagePkgList
	return m, nil
}

// savePendingCfg 执行包操作前把配置页里未保存的改动落盘，避免随后被磁盘配置覆盖丢失
func (m *MainModel) savePendingCfg(active *core.Project) error {
	if !m.cfgModified {
		return nil
	}
	if err := active.SaveConfig(m.editingCfg); err != nil {
		return err
	}
	m.cfgModified = false
	return nil
}

// reloadCfg 以磁盘配置为准刷新编辑副本
func (m *MainModel) reloadCfg(active *core.Project) {
	m.editingCfg = active.Config()
	m.cfgModified = false
}

func (m MainModel) handleDepsListKey(key string) (tea.Model, tea.Cmd) {
	active := m.solution.ActiveProject()
	if active == nil {
		m.page = PageConfig
		return m, nil
	}
	deps := active.Config().Dependencies

	switch key {
	case "up":
		if m.depsCursor > 0 {
			m.depsCursor--
		}
	case "down":
		if m.depsCursor < len(deps)-1 {
			m.depsCursor++
		}
	case "a":
		return m.enterPkgList()
	case "d":
		if m.depsCursor < len(deps) {
			return m.uninstallDep(deps[m.depsCursor].Name)
		}
	case "r":
		if m.depsCursor < len(deps) {
			return m.reinstallDep(deps[m.depsCursor])
		}
	case "u":
		return m.reinstallAll()
	case "esc", "q":
		if m.directMode && key == "q" {
			return m, tea.Quit
		}
		m.page = PageConfig
		m.cursor = configRowDependencies
	}
	return m, nil
}

func (m MainModel) handlePkgListKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up":
		if m.pkgCursor > 0 {
			m.pkgCursor--
		}
	case "down":
		if m.pkgCursor < len(m.repoSummaries)-1 {
			m.pkgCursor++
		}
	case "enter":
		if m.pkgCursor < len(m.repoSummaries) {
			return m.installPackage(m.repoSummaries[m.pkgCursor].Latest)
		}
	case "v", "right", "l":
		return m.openPkgVersions()
	case "esc", "q":
		if m.directMode && key == "q" {
			return m, tea.Quit
		}
		m.page = PageDepsList
	}
	return m, nil
}

// openPkgVersions 进入选中包的版本列表页
func (m MainModel) openPkgVersions() (tea.Model, tea.Cmd) {
	if m.pkgCursor >= len(m.repoSummaries) {
		return m, nil
	}
	summary := m.repoSummaries[m.pkgCursor]
	m.repoPkgs = append(m.repoPkgs[:0], summary.Versions...)
	m.pkgVersionOwner = summary.Name
	m.pkgParentCursor = m.pkgCursor
	m.pkgCursor = 0
	m.page = PagePkgVersions
	return m, nil
}

func (m MainModel) handlePkgVersionsKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up":
		if m.pkgCursor > 0 {
			m.pkgCursor--
		}
	case "down":
		if m.pkgCursor < len(m.repoPkgs)-1 {
			m.pkgCursor++
		}
	case "enter":
		if m.pkgCursor < len(m.repoPkgs) {
			return m.installPackage(m.repoPkgs[m.pkgCursor])
		}
	case "esc", "q":
		if m.directMode && key == "q" {
			return m, tea.Quit
		}
		m.page = PagePkgList
		m.pkgCursor = m.pkgParentCursor
	}
	return m, nil
}

// installPackage 把仓库中的包安装到活动项目（自动写入配置）
func (m MainModel) installPackage(pkg core.PackageInfo) (tea.Model, tea.Cmd) {
	active := m.solution.ActiveProject()
	if active == nil {
		m.statusMsg = "No active project"
		m.statusType = "error"
		return m, nil
	}
	if err := (&m).savePendingCfg(active); err != nil {
		m.statusMsg = "Save failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	dep := core.Dependency{Name: pkg.Manifest.Name, Version: pkg.Manifest.Version}
	if _, err := m.pm.InstallToProject(active, dep); err != nil {
		m.statusMsg = "Install failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	(&m).reloadCfg(active)
	m.depsCursor = indexOfDependency(active.Config().Dependencies, dep.Name)
	m.statusMsg = fmt.Sprintf("Installed %s@%s", dep.Name, dep.Version)
	m.statusType = "success"
	m.page = PageDepsList
	return m, nil
}

// uninstallDep 卸载依赖，并清理已安装的文件
func (m MainModel) uninstallDep(name string) (tea.Model, tea.Cmd) {
	active := m.solution.ActiveProject()
	if active == nil {
		m.page = PageConfig
		return m, nil
	}
	if err := (&m).savePendingCfg(active); err != nil {
		m.statusMsg = "Save failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	removed, err := active.UninstallDependency(name)
	if err != nil {
		m.statusMsg = "Remove failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	(&m).reloadCfg(active)
	if n := len(active.Config().Dependencies); m.depsCursor >= n {
		m.depsCursor = n - 1
		if m.depsCursor < 0 {
			m.depsCursor = 0
		}
	}
	m.statusMsg = fmt.Sprintf("Removed %s (%d file(s) cleaned)", name, len(removed))
	m.statusType = "success"
	return m, nil
}

// reinstallDep 重新安装指定依赖（修复文件缺失或按配置换回指定版本）
func (m MainModel) reinstallDep(dep core.Dependency) (tea.Model, tea.Cmd) {
	active := m.solution.ActiveProject()
	if active == nil {
		m.page = PageConfig
		return m, nil
	}
	if err := (&m).savePendingCfg(active); err != nil {
		m.statusMsg = "Save failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	if _, err := m.pm.InstallToProject(active, dep); err != nil {
		m.statusMsg = "Reinstall failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	(&m).reloadCfg(active)
	m.statusMsg = fmt.Sprintf("Reinstalled %s@%s", dep.Name, dep.Version)
	m.statusType = "success"
	return m, nil
}

// reinstallAll 重新安装配置中声明的全部依赖
func (m MainModel) reinstallAll() (tea.Model, tea.Cmd) {
	active := m.solution.ActiveProject()
	if active == nil {
		m.page = PageConfig
		return m, nil
	}
	if err := (&m).savePendingCfg(active); err != nil {
		m.statusMsg = "Save failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	manifests, err := m.pm.InstallProjectDeps(active)
	if err != nil {
		m.statusMsg = "Reinstall failed: " + err.Error()
		m.statusType = "error"
		return m, nil
	}

	(&m).reloadCfg(active)
	m.statusMsg = fmt.Sprintf("Reinstalled %d package(s)", len(manifests))
	m.statusType = "success"
	return m, nil
}

// indexOfDependency 返回依赖在列表中的下标，找不到返回 0
func indexOfDependency(deps []core.Dependency, name string) int {
	for i, d := range deps {
		if d.Name == name {
			return i
		}
	}
	return 0
}

// ===================== 配置子页面：编辑列表项 =====================

func (m MainModel) getEditList() []string {
	switch m.cfgEditMode {
	case "libs":
		return m.editingCfg.LegacyDeps.Libs
	case "lib_dirs":
		return m.editingCfg.LegacyDeps.LibDirs
	case "inc_dirs":
		return m.editingCfg.LegacyDeps.IncDirs
	case "src_dirs":
		return m.editingCfg.SourceDirs
	case "platforms":
		return normalizedPlatforms(m.editingCfg.Platforms)
	case "extra_flags":
		return extraFlagsOf(m.editingCfg)
	case "toolchains":
		return formatToolchains(m.editingCfg.Toolchains)
	case "go_tags":
		return append([]string(nil), goOptionValues(m.editingCfg).BuildTags...)
	case "go_extra_args":
		return append([]string(nil), goOptionValues(m.editingCfg).ExtraArgs...)
	case "go_module_dir":
		dir := goOptionValues(m.editingCfg).ModuleDir
		if strings.TrimSpace(dir) == "" {
			dir = "."
		}
		return []string{dir}
	case "go_entry":
		entry := goOptionValues(m.editingCfg).Entry
		if strings.TrimSpace(entry) == "" {
			entry = "."
		}
		return []string{entry}
	case "go_ldflags":
		return []string{goOptionValues(m.editingCfg).LDFlags}
	}
	return nil
}

// setEditList 写回当前编辑列表。必须使用指针接收者，否则修改会丢失。
func (m *MainModel) setEditList(items []string) {
	switch m.cfgEditMode {
	case "libs":
		m.editingCfg.LegacyDeps.Libs = items
	case "lib_dirs":
		m.editingCfg.LegacyDeps.LibDirs = items
	case "inc_dirs":
		m.editingCfg.LegacyDeps.IncDirs = items
	case "src_dirs":
		m.editingCfg.SourceDirs = items
	case "platforms":
		m.editingCfg.Platforms = items
	case "extra_flags":
		flags := append([]string(nil), items...)
		if m.editingCfg.BuildMode == core.BuildModeRelease {
			m.editingCfg.BuildOptions.Release.ExtraFlags = flags
		} else {
			m.editingCfg.BuildOptions.Debug.ExtraFlags = flags
		}
	case "toolchains":
		m.editingCfg.Toolchains = parseToolchains(items)
	case "go_tags":
		m.ensureGoOptions().BuildTags = items
	case "go_extra_args":
		m.ensureGoOptions().ExtraArgs = items
	case "go_module_dir":
		if len(items) > 0 {
			m.ensureGoOptions().ModuleDir = items[0]
		} else {
			m.ensureGoOptions().ModuleDir = ""
		}
	case "go_entry":
		if len(items) > 0 {
			m.ensureGoOptions().Entry = items[0]
		} else {
			m.ensureGoOptions().Entry = ""
		}
	case "go_ldflags":
		if len(items) > 0 {
			m.ensureGoOptions().LDFlags = items[0]
		} else {
			m.ensureGoOptions().LDFlags = ""
		}
	}
	m.cfgModified = true
}

// handleCfgEditInput 处理列表项内联输入（自己维护字符缓冲，支持多字节字符）
func (m MainModel) handleCfgEditInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	switch key {
	case "enter":
		val := strings.TrimSpace(string(m.cfgEditRunes))
		m.cfgEditRunes = nil
		m.cfgEditValue = ""
		m.cfgEditFocus = 0
		if val == "" && !isScalarCfgEdit(m.cfgEditMode) {
			m.statusMsg = "Empty input, item not saved"
			m.statusType = "error"
			return m, nil
		}
		if m.cfgEditMode == "platforms" {
			norm, err := core.NormalizePlatform(val)
			if err != nil {
				m.statusMsg = "Invalid platform: " + err.Error()
				m.statusType = "error"
				return m, nil
			}
			val = norm
		}
		if m.cfgEditMode == "toolchains" {
			parts := strings.SplitN(val, "=", 2)
			if len(parts) != 2 {
				m.statusMsg = "Expected <platform>=<toolchain.cmake>"
				m.statusType = "error"
				return m, nil
			}
			plat, err := core.NormalizePlatform(strings.TrimSpace(parts[0]))
			if err != nil {
				m.statusMsg = "Invalid platform: " + err.Error()
				m.statusType = "error"
				return m, nil
			}
			path := strings.TrimSpace(parts[1])
			if path == "" {
				m.statusMsg = "Toolchain path required"
				m.statusType = "error"
				return m, nil
			}
			val = plat + "=" + path
		}
		if m.cfgEditMode == "go_entry" && val == "" {
			val = "."
		}
		(&m).applyEditValue(val)
		if isScalarCfgEdit(m.cfgEditMode) {
			m.page = PageConfig
		}
		m.statusMsg = "Item saved: " + val
		m.statusType = "success"
	case "esc":
		m.cfgEditRunes = nil
		m.cfgEditValue = ""
		m.cfgEditFocus = 0
		if isScalarCfgEdit(m.cfgEditMode) {
			m.page = PageConfig
		}
		m.statusMsg = "Edit cancelled"
		m.statusType = "info"
	case "backspace", "ctrl+h":
		if len(m.cfgEditRunes) > 0 {
			m.cfgEditRunes = m.cfgEditRunes[:len(m.cfgEditRunes)-1]
		}
	case "ctrl+u":
		m.cfgEditRunes = nil
	default:
		// 过滤控制键，只接受可打印字符
		if len(msg.Runes) > 0 && !msg.Alt {
			m.cfgEditRunes = append(m.cfgEditRunes, msg.Runes...)
		}
	}

	m.cfgEditValue = string(m.cfgEditRunes)
	return m, nil
}

// applyEditValue 把输入值写入当前编辑列表（越界则追加）
func (m *MainModel) applyEditValue(val string) {
	items := m.getEditList()
	if m.cfgEditCursor >= len(items) {
		items = append(items, val)
		m.cfgEditCursor = len(items) - 1
	} else {
		items[m.cfgEditCursor] = val
	}
	m.setEditList(items)
}

func (m MainModel) handleCfgEditKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	items := m.getEditList()
	switch key {
	case "up":
		if m.cfgEditCursor > 0 {
			m.cfgEditCursor--
		}
	case "down":
		if m.cfgEditCursor < len(items) {
			m.cfgEditCursor++
		}
	case "a":
		m.cfgEditCursor = len(items)
		m.cfgEditRunes = nil
		m.cfgEditValue = ""
		m.cfgEditFocus = 1
	case "enter":
		m.cfgEditValue = ""
		m.cfgEditRunes = nil
		if m.cfgEditCursor < len(items) {
			m.cfgEditRunes = []rune(items[m.cfgEditCursor])
			m.cfgEditValue = items[m.cfgEditCursor]
		}
		m.cfgEditFocus = 1
	case "d":
		if m.cfgEditCursor < len(items) {
			m.setEditList(append(append([]string{}, items[:m.cfgEditCursor]...), items[m.cfgEditCursor+1:]...))
			remaining := m.getEditList()
			if m.cfgEditCursor >= len(remaining) && len(remaining) > 0 {
				m.cfgEditCursor = len(remaining) - 1
			}
			m.statusMsg = "Item deleted"
			m.statusType = "info"
		}
	case "esc", "q":
		if m.directMode && key == "q" {
			return m, tea.Quit
		}
		m.page = PageConfig
		m.cursor = 0
		return m, nil
	}
	return m, nil
}

func toggleBuildMode(m core.BuildMode) core.BuildMode {
	if m == core.BuildModeDebug {
		return core.BuildModeRelease
	}
	return core.BuildModeDebug
}

func cycleGenerateType(t core.GenerateType) core.GenerateType {
	types := []core.GenerateType{
		core.GenerateTypeExecutable,
		core.GenerateTypeStaticLib,
		core.GenerateTypeSharedLib,
	}
	for i, tt := range types {
		if tt == t {
			return types[(i+1)%len(types)]
		}
	}
	return core.GenerateTypeExecutable
}

// platformDisplay 返回配置的目标平台显示文本（未设置时显示宿主平台）
func platformDisplay(cfg core.ProjectConfig) string {
	if raw := strings.TrimSpace(cfg.TargetPlatform); raw != "" {
		if norm, err := core.NormalizePlatform(raw); err == nil {
			return norm
		}
		return raw
	}
	return core.HostPlatform() + " (host)"
}

// normalizedPlatforms 返回规范化后的平台列表（非法项按原文保留）
func normalizedPlatforms(list []string) []string {
	out := make([]string, 0, len(list))
	for _, raw := range list {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if norm, err := core.NormalizePlatform(raw); err == nil {
			out = append(out, norm)
		} else {
			out = append(out, raw)
		}
	}
	return out
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it == "" || seen[it] {
			continue
		}
		seen[it] = true
		out = append(out, it)
	}
	return out
}

// platformChoices 返回“目标平台”可循环切换的平台列表：
// 已声明 platforms 时只在其中循环；否则给出宿主 + 常见目标平台候选。
func platformChoices(cfg core.ProjectConfig) []string {
	if declared := dedupeStrings(normalizedPlatforms(cfg.Platforms)); len(declared) > 0 {
		return declared
	}
	host := core.HostPlatform()
	return dedupeStrings([]string{
		host,
		"windows-amd64", "linux-amd64", "linux-arm64",
		"windows-386", "windows-arm64", "darwin-arm64", "darwin-amd64",
	})
}

// extraFlagsOf 返回当前构建模式对应的额外编译旗标（build_options.<mode>.extra_flags）
func extraFlagsOf(cfg core.ProjectConfig) []string {
	if cfg.BuildMode == core.BuildModeRelease {
		return append([]string(nil), cfg.BuildOptions.Release.ExtraFlags...)
	}
	return append([]string(nil), cfg.BuildOptions.Debug.ExtraFlags...)
}

func goOptionValues(cfg core.ProjectConfig) core.GoOptions {
	if cfg.Go == nil {
		return core.GoOptions{}
	}
	return *cfg.Go
}

func (m *MainModel) ensureGoOptions() *core.GoOptions {
	if m.editingCfg.Go == nil {
		m.editingCfg.Go = &core.GoOptions{}
	}
	return m.editingCfg.Go
}

// startScalarEdit 进入单值字段编辑（直接处于输入状态）
func (m MainModel) startScalarEdit(mode string) (tea.Model, tea.Cmd) {
	val := ""
	switch mode {
	case "go_module_dir":
		val = goOptionValues(m.editingCfg).ModuleDir
		if strings.TrimSpace(val) == "" {
			val = "."
		}
	case "go_entry":
		val = goOptionValues(m.editingCfg).Entry
		if strings.TrimSpace(val) == "" {
			val = "."
		}
	case "go_ldflags":
		val = goOptionValues(m.editingCfg).LDFlags
	}
	m.page = PageCfgEdit
	m.cfgEditMode = mode
	m.cfgEditCursor = 0
	m.cfgEditRunes = []rune(val)
	m.cfgEditValue = val
	m.cfgEditFocus = 1
	return m, nil
}

func scalarCfgEditTitle(mode string) (string, bool) {
	switch mode {
	case "go_module_dir":
		return "Edit Go Module Dir", true
	case "go_entry":
		return "Edit Go Entry", true
	case "go_ldflags":
		return "Edit Go LDFlags", true
	}
	return "", false
}

func isScalarCfgEdit(mode string) bool {
	_, ok := scalarCfgEditTitle(mode)
	return ok
}

// toolchainsDisplay 返回 toolchains 配置的展示文本
func toolchainsDisplay(cfg core.ProjectConfig) string {
	if len(cfg.Toolchains) == 0 {
		return "[]"
	}
	return "[" + strings.Join(formatToolchains(cfg.Toolchains), " ") + "]"
}

func formatToolchains(m map[string]string) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		nk := k
		if norm, err := core.NormalizePlatform(k); err == nil {
			nk = norm
		}
		out = append(out, nk+"="+m[k])
	}
	return out
}

func parseToolchains(items []string) map[string]string {
	if len(items) == 0 {
		return nil
	}
	out := make(map[string]string, len(items))
	for _, it := range items {
		parts := strings.SplitN(it, "=", 2)
		if len(parts) != 2 {
			continue
		}
		platform := strings.TrimSpace(parts[0])
		path := strings.TrimSpace(parts[1])
		if platform == "" || path == "" {
			continue
		}
		if norm, err := core.NormalizePlatform(platform); err == nil {
			platform = norm
		}
		out[platform] = path
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ===================== View =====================

func (m MainModel) View() string {
	if !m.ready {
		return "Loading..."
	}
	if m.loading {
		return lipgloss.NewStyle().Padding(2).Render(
			titleStyle.Render("Project Manager") + "\n\n" +
				m.spinner.View() + " " + m.loadMsg)
	}

	var content string
	switch m.page {
	case PageCreateProject:
		content = m.renderCreateProject()
	case PageLoadProject:
		content = m.renderLoadProject()
	case PageBuild:
		content = m.renderBuildPage()
	case PageBuildLog:
		content = m.renderBuildLogPage()
	case PageConfig:
		content = m.renderConfigPage()
	case PageDepsEdit, PageLibDirsEdit, PageIncDirsEdit, PageSrcDirsEdit, PageCfgEdit:
		content = m.renderCfgEditPage()
	case PageDepsList:
		content = m.renderDepsList()
	case PagePkgList:
		content = m.renderPkgList()
	case PagePkgVersions:
		content = m.renderPkgVersions()
	case PageList:
		content = m.renderListPage()
	default:
		content = m.renderMainMenu()
	}

	return lipgloss.NewStyle().Padding(1, 2).Render(content)
}

// ===================== 渲染函数 =====================

// statusStyle 按状态类型返回样式，info 不再被误显示为错误
func statusStyle(t string) lipgloss.Style {
	switch t {
	case "error":
		return errorStyle
	case "success":
		return successStyle
	case "info":
		return dimStyle
	default:
		return helpStyle
	}
}

// renderStatus 渲染状态行（为空时返回空串）
func (m MainModel) renderStatus() string {
	if m.statusMsg == "" {
		return ""
	}
	return "\n" + statusStyle(m.statusType).Render("• "+m.statusMsg)
}

func (m MainModel) renderMainMenu() string {
	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Project Manager") + "\n\n")

	active := m.solution.ActiveProject()
	if active != nil {
		cfg := active.Config()
		sb.WriteString(activeStyle.Render(fmt.Sprintf("◆ Active: %s  [%s]", cfg.Name, cfg.BuildMode)) + "\n")
		sb.WriteString(fmt.Sprintf("  Path:     %s\n", cfg.Path))
		if core.BuildSystemOf(cfg) == "go" {
			entry := strings.TrimSpace(active.GoOptions().Entry)
			if entry == "" {
				entry = "."
			}
			sb.WriteString(fmt.Sprintf("  Version:  %s  |  Go  |  entry %s\n", cfg.Version, entry))
			sb.WriteString(fmt.Sprintf("  Main:     %s\n\n", cfg.MainFile))
		} else {
			sb.WriteString(fmt.Sprintf("  Version:  %s  |  C++%d  |  %s\n", cfg.Version, cfg.CXXStandard, cfg.GenerateType))
			sb.WriteString(fmt.Sprintf("  Main:     %s\n", cfg.MainFile))
			sb.WriteString(fmt.Sprintf("  Deps: %d  |  Targets: %d\n\n", len(cfg.Dependencies), len(cfg.Targets)))
		}
	} else {
		sb.WriteString(dimStyle.Render("◇ No active project") + "\n\n")
	}
	sb.WriteString(fmt.Sprintf("Loaded projects: %d\n\n", m.solution.Size()))

	items := []string{
		"Load / Open Project",
		"Create New Project",
	}
	if m.solution.Size() > 0 {
		items = append(items,
			"Build (Incremental)",
			"Rebuild (Clean + Build)",
			"Run",
			"Configure",
			"Clean Artifacts",
			"List Projects",
		)
	}
	items = append(items, "Quit")

	for i, it := range items {
		if i == m.cursor {
			sb.WriteString(cursorStyle.Render(fmt.Sprintf(" ▶ %s", it)) + "\n")
		} else {
			sb.WriteString(normalStyle.Render(fmt.Sprintf("   %s", it)) + "\n")
		}
	}

	if m.statusMsg != "" {
		sb.WriteString(m.renderStatus())
	}

	sb.WriteString("\n" + helpStyle.Render("↑↓ move • enter select • q quit"))
	return sb.String()
}

func (m MainModel) renderCreateProject() string {
	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Create Project") + "\n\n")
	sb.WriteString(fmt.Sprintf("  Name:    %s\n", m.inputs[0].View()))
	sb.WriteString(fmt.Sprintf("  Parent:  %s\n", m.inputs[1].View()))
	sb.WriteString("\n" + helpStyle.Render("↑↓ switch field • enter create • esc back"))
	sb.WriteString(m.renderStatus())
	return sb.String()
}

func (m MainModel) renderLoadProject() string {
	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Load Project") + "\n\n")
	sb.WriteString("  Path:  " + m.loadInput.View() + "\n")
	sb.WriteString("\n" + helpStyle.Render("enter load • esc back  (directory containing .pmconfig/config.json)"))
	sb.WriteString(m.renderStatus())
	return sb.String()
}

func (m MainModel) renderBuildPage() string {
	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Build") + "\n\n")

	active := m.solution.ActiveProject()
	if active == nil {
		return "No active project."
	}
	cfg := active.Config()
	sb.WriteString(fmt.Sprintf("Project: %s  |  Mode: %s\n\n", cfg.Name, cfg.BuildMode))

	items := []string{
		"Build (incremental)",
		"Rebuild (clean + build)",
		"Switch to Debug mode",
		"Switch to Release mode",
	}
	for i, it := range items {
		if i == m.cursor {
			sb.WriteString(cursorStyle.Render(fmt.Sprintf(" ▶ %s", it)) + "\n")
		} else {
			sb.WriteString(normalStyle.Render(fmt.Sprintf("   %s", it)) + "\n")
		}
	}

	hint := "\n↑↓ move • enter select • esc back"
	if len(m.buildLog) > 0 {
		hint += " • l view last log"
	}
	sb.WriteString(helpStyle.Render(hint))
	sb.WriteString(m.renderStatus())
	return sb.String()
}

func (m MainModel) renderBuildLogPage() string {
	var sb strings.Builder
	status := "Build succeeded"
	if m.statusType == "error" {
		status = "Build failed"
	}
	sb.WriteString(titleStyle.Render("Build Log") + "  " +
		statusStyle(m.statusType).Render(status) + "\n\n")

	if len(m.buildLog) == 0 {
		sb.WriteString(dimStyle.Render("  (no output)\n"))
	}

	pageSize := m.logPageSize()
	start := m.logOffset
	if start > m.maxLogOffset() {
		start = m.maxLogOffset()
	}
	end := start + pageSize
	if end > len(m.buildLog) {
		end = len(m.buildLog)
	}

	for _, line := range m.buildLog[start:end] {
		style := normalStyle
		lower := strings.ToLower(line)
		if strings.Contains(lower, "error") || strings.Contains(lower, "错误") {
			style = errorStyle
		}
		sb.WriteString(style.Render("  "+line) + "\n")
	}

	if len(m.buildLog) > pageSize {
		sb.WriteString(dimStyle.Render(fmt.Sprintf("\n  lines %d-%d / %d",
			start+1, end, len(m.buildLog))))
	}
	sb.WriteString(m.renderStatus())
	sb.WriteString("\n" + helpStyle.Render("↑↓/jk scroll • pgup/pgdn • g/G top/bottom • esc back"))
	return sb.String()
}

func (m MainModel) renderConfigPage() string {
	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Configure") + "\n\n")

	cfg := m.editingCfg
	isGo := core.BuildSystemOf(cfg) == "go"
	rows := m.configRows()
	for i, row := range rows {
		if i == m.cursor {
			sb.WriteString(cursorStyle.Render(fmt.Sprintf(" ▶ %s", row.line)) + "\n")
		} else {
			sb.WriteString(normalStyle.Render(fmt.Sprintf("   %s", row.line)) + "\n")
		}
	}

	sb.WriteString(fmt.Sprintf("\n\n  [s] Save & Exit  |  [c] Cancel\n"))
	if m.cfgModified {
		sb.WriteString(dimStyle.Render("  * Modified\n"))
	}
	if isGo {
		sb.WriteString(dimStyle.Render("  Dependencies are managed by go.mod (use 'go get' / 'go mod tidy')"))
		if m.directMode {
			sb.WriteString(helpStyle.Render("\n↑↓ move cursor • b/p/f/s/c shortcuts • q quit"))
		} else {
			sb.WriteString(helpStyle.Render("\n↑↓ move cursor • b/p/f/s/c shortcuts • esc cancel"))
		}
	} else {
		sb.WriteString(dimStyle.Render("  Libraries / Lib Dirs / Include Dirs are filled automatically by 'pm pkg install'"))
		if m.directMode {
			sb.WriteString(helpStyle.Render("\n↑↓ move cursor • b/p/g/f/s/c shortcuts • q quit"))
		} else {
			sb.WriteString(helpStyle.Render("\n↑↓ move cursor • b/p/g/f/s/c shortcuts • esc cancel"))
		}
	}
	sb.WriteString(m.renderStatus())
	return sb.String()
}

func (m MainModel) renderListPage() string {
	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Projects") + "\n\n")

	paths := m.solution.ProjectPaths()
	if len(paths) == 0 {
		sb.WriteString("No projects loaded.\n")
		return sb.String()
	}

	active := m.solution.ActiveProject()
	activePath := ""
	if active != nil {
		activePath = active.Config().Path
	}

	for i, p := range paths {
		name := m.solution.ProjectNameFromPath(p)
		prefix := "  "
		if p == activePath {
			prefix = "◆ "
		}

		line := fmt.Sprintf("%s%s", prefix, name)
		if i == m.cursor {
			line = cursorStyle.Render(fmt.Sprintf(" ▶ %s", line))
		} else if p == activePath {
			line = activeStyle.Render(fmt.Sprintf("   %s", line))
		} else {
			line = normalStyle.Render(fmt.Sprintf("   %s", line))
		}
		sb.WriteString(line + "\n")
		sb.WriteString(dimStyle.Render(fmt.Sprintf("     %s", p)) + "\n\n")
	}

	if m.directMode {
		sb.WriteString(helpStyle.Render("↑↓ move • enter open in VS Code • q quit"))
		sb.WriteString("\n" + helpStyle.Render("enter switches the active project and opens it in VS Code"))
	} else {
		sb.WriteString(helpStyle.Render("↑↓ move • enter select • esc back"))
		sb.WriteString("\n" + helpStyle.Render("select to switch active project"))
	}
	return sb.String()
}

// renderDepsList 依赖列表页：显示已安装的包、版本与安装状态
func (m MainModel) renderDepsList() string {
	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Dependencies") + "\n\n")

	active := m.solution.ActiveProject()
	if active == nil {
		return "No active project."
	}
	cfg := active.Config()
	sb.WriteString(fmt.Sprintf("Project: %s   (lib/%s)\n\n", cfg.Name, cfg.BuildMode))

	if len(cfg.Dependencies) == 0 {
		sb.WriteString(dimStyle.Render("  (no dependencies)") + "\n")
	}
	for i, d := range cfg.Dependencies {
		status := active.DependencyStatus(m.pm, d)
		line := fmt.Sprintf("%-18s %-10s %s", d.Name, d.Version, status)
		if i == m.depsCursor {
			sb.WriteString(cursorStyle.Render(" ▶ "+line) + "\n")
		} else {
			style := normalStyle
			if status != "installed" {
				style = errorStyle
			}
			sb.WriteString(style.Render("   "+line) + "\n")
		}
	}

	if n := len(cfg.LegacyDeps.IncDirs) + len(cfg.LegacyDeps.LibDirs); n > 0 {
		sb.WriteString(dimStyle.Render(fmt.Sprintf("\n  %d extra dir(s) registered by packages", n)))
	}

	sb.WriteString(helpStyle.Render("\n↑↓ select • a add • r reinstall • u reinstall all • d remove • esc back"))
	sb.WriteString(m.renderStatus())
	return sb.String()
}

// renderPkgList 安装页：每个包一行（默认显示最新版本），回车装进当前项目。
func (m MainModel) renderPkgList() string {
	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Install Package") + "\n\n")
	sb.WriteString(dimStyle.Render("Repository: "+m.pm.RepoDir()) + "\n\n")

	if len(m.repoSummaries) == 0 {
		sb.WriteString("No packages in repository.\n")
		sb.WriteString(dimStyle.Render("\nCreate one with: pm pkg create <dir>"))
		sb.WriteString(m.renderStatus())
		return sb.String()
	}

	installed := map[string]string{}
	if active := m.solution.ActiveProject(); active != nil {
		for _, d := range active.Config().Dependencies {
			installed[d.Name] = d.Version
		}
	}

	for i, s := range m.repoSummaries {
		desc := s.Latest.Manifest.Description
		if desc == "" {
			desc = "-"
		}

		tags := make([]string, 0, 3)
		if len(s.Versions) > 1 {
			tags = append(tags, fmt.Sprintf("%d versions", len(s.Versions)))
		}
		if m.pm.IsBuiltin(s.Latest.File) {
			tags = append(tags, "builtin")
		}
		if cur, ok := installed[s.Name]; ok {
			if cur == s.Latest.Manifest.Version {
				tags = append(tags, "installed")
			} else {
				tags = append(tags, fmt.Sprintf("upgrade %s -> %s", cur, s.Latest.Manifest.Version))
			}
		}
		tag := ""
		if len(tags) > 0 {
			tag = "  [" + strings.Join(tags, ", ") + "]"
		}

		line := fmt.Sprintf("%-18s %-10s %s%s", s.Name, s.Latest.Manifest.Version, desc, tag)
		if i == m.pkgCursor {
			sb.WriteString(cursorStyle.Render(" ▶ "+line) + "\n")
		} else {
			sb.WriteString(normalStyle.Render("   "+line) + "\n")
		}
	}

	sb.WriteString(helpStyle.Render("\n↑↓ select • enter install latest • v versions • esc back"))
	sb.WriteString(m.renderStatus())
	return sb.String()
}

// renderPkgVersions 版本页：列出选中包的所有版本，回车安装指定版本。
func (m MainModel) renderPkgVersions() string {
	var sb strings.Builder
	title := "Package Versions"
	if m.pkgVersionOwner != "" {
		title += ": " + m.pkgVersionOwner
	}
	sb.WriteString(titleStyle.Render(title) + "\n\n")
	sb.WriteString(dimStyle.Render("Repository: "+m.pm.RepoDir()) + "\n\n")

	if len(m.repoPkgs) == 0 {
		sb.WriteString("No versions available.\n")
		sb.WriteString(helpStyle.Render("\nesc back"))
		sb.WriteString(m.renderStatus())
		return sb.String()
	}

	installed := map[string]string{}
	if active := m.solution.ActiveProject(); active != nil {
		for _, d := range active.Config().Dependencies {
			installed[d.Name] = d.Version
		}
	}

	for i, p := range m.repoPkgs {
		desc := p.Manifest.Description
		if desc == "" {
			desc = "-"
		}

		tags := make([]string, 0, 3)
		if i == 0 {
			tags = append(tags, "latest")
		}
		if m.pm.IsBuiltin(p.File) {
			tags = append(tags, "builtin")
		}
		if cur, ok := installed[p.Manifest.Name]; ok && cur == p.Manifest.Version {
			tags = append(tags, "installed")
		}
		tag := ""
		if len(tags) > 0 {
			tag = "  [" + strings.Join(tags, ", ") + "]"
		}

		line := fmt.Sprintf("%-10s %-10s %s%s", p.Manifest.Version, core.FormatSize(p.Size), desc, tag)
		if i == m.pkgCursor {
			sb.WriteString(cursorStyle.Render(" ▶ "+line) + "\n")
		} else {
			sb.WriteString(normalStyle.Render("   "+line) + "\n")
		}
	}

	sb.WriteString(helpStyle.Render("\n↑↓ select • enter install • esc back"))
	sb.WriteString(m.renderStatus())
	return sb.String()
}

func (m MainModel) renderCfgEditPage() string {
	var sb strings.Builder
	if title, ok := scalarCfgEditTitle(m.cfgEditMode); ok {
		sb.WriteString(titleStyle.Render(title) + "\n\n")
		sb.WriteString("  Input: " + string(m.cfgEditRunes) + "_\n")
		sb.WriteString(dimStyle.Render("  enter=save  esc=cancel"))
		sb.WriteString(m.renderStatus())
		return sb.String()
	}
	title := "Edit Libraries"
	switch m.cfgEditMode {
	case "lib_dirs":
		title = "Edit Library Dirs"
	case "inc_dirs":
		title = "Edit Include Dirs"
	case "src_dirs":
		title = "Edit Source Dirs"
	case "platforms":
		title = "Edit Platforms"
	case "extra_flags":
		title = "Edit Extra Flags (" + string(m.editingCfg.BuildMode) + ")"
	case "toolchains":
		title = "Edit Toolchains"
	case "go_tags":
		title = "Edit Build Tags"
	case "go_extra_args":
		title = "Edit Go Extra Args"
	}
	sb.WriteString(titleStyle.Render(title) + "\n\n")
	if m.cfgEditMode == "toolchains" {
		sb.WriteString(dimStyle.Render("  format: <platform>=<toolchain.cmake path>, e.g. windows-amd64=cmake/mingw.cmake") + "\n\n")
	}

	items := m.getEditList()
	for i, item := range items {
		if i == m.cfgEditCursor && m.cfgEditFocus == 0 {
			sb.WriteString(cursorStyle.Render(fmt.Sprintf(" ▶ %s", item)) + "\n")
		} else {
			sb.WriteString(normalStyle.Render(fmt.Sprintf("   %s", item)) + "\n")
		}
	}
	if m.cfgEditCursor == len(items) && m.cfgEditFocus == 0 {
		sb.WriteString(cursorStyle.Render(" ▶ [+ Add New]") + "\n")
	} else {
		sb.WriteString(normalStyle.Render("   [+ Add New]") + "\n")
	}

	if m.cfgEditFocus == 1 {
		isEdit := m.cfgEditCursor < len(items)
		prompt := "Input (new item): "
		if isEdit {
			prompt = "Input (edit): "
		}
		sb.WriteString("\n  " + prompt + string(m.cfgEditRunes) + "_\n")
		sb.WriteString(dimStyle.Render("  enter=save  esc=cancel"))
	} else {
		hint := "↑↓ select • a add • d delete • enter edit • esc back"
		if m.directMode {
			hint = "↑↓ select • a add • d delete • enter edit • q quit"
		}
		sb.WriteString("\n" + helpStyle.Render(hint))
	}
	sb.WriteString(m.renderStatus())
	return sb.String()
}

func RunTUI(s *core.Solution) error {
	m := NewMainModel(s)
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

// openInEditor 用编辑器（默认 VS Code 的 code 命令）打开项目目录。
// 命令不存在或启动失败时返回错误，由调用方决定如何提示。
// 可通过 PM_EDITOR 环境变量指定其它编辑器命令，如 PM_EDITOR="code-insiders"。
func openInEditor(path string) error {
	exe, extraArgs := editorCommand()
	bin, err := exec.LookPath(exe)
	if err != nil {
		return fmt.Errorf("editor %q not found in PATH (VS Code users: install it or put 'code' in PATH; you can also set PM_EDITOR)", exe)
	}

	args := append(extraArgs, path)
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		// Windows 上 code 等命令通常是 .cmd 批处理包装，需要经 cmd /c 启动
		cmdArgs := append([]string{"/c", bin}, args...)
		cmd = exec.Command("cmd", cmdArgs...)
	} else {
		cmd = exec.Command(bin, args...)
	}
	// 后台启动，不等待：code CLI 会把请求交给 VS Code 实例后自行退出
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to launch %s: %w", exe, err)
	}
	return nil
}

// editorCommand 返回打开项目的编辑器命令与附加参数（默认 code，可用 PM_EDITOR 覆盖）
func editorCommand() (string, []string) {
	if v := strings.TrimSpace(os.Getenv("PM_EDITOR")); v != "" {
		fields := strings.Fields(v)
		return fields[0], fields[1:]
	}
	return "code", nil
}

// newProjectListModel 构造 pm -l 使用的项目列表模型：直接模式进入列表页，
// 并把光标定位到当前活动项目，避免误按回车切换到其它项目。
func newProjectListModel(s *core.Solution) MainModel {
	m := NewMainModel(s)
	m.directMode = true
	m.page = PageList
	m.cursor = m.listCursorForActive()
	return m
}

// RunProjectList 直接进入项目列表页，q/esc 直接退出；回车选择项目后
// 切换活动项目并调用编辑器（默认 VS Code）打开。
func RunProjectList(s *core.Solution) error {
	m := newProjectListModel(s)
	if m.solution.Size() == 0 {
		fmt.Println("No projects loaded. Use 'pm tui' to load projects.")
		return nil
	}
	p := tea.NewProgram(m, tea.WithAltScreen())
	final, err := p.Run()
	if err != nil {
		return err
	}
	if mm, ok := final.(MainModel); ok && mm.openInEditorPath != "" {
		fmt.Printf("Opening %s in editor...\n", mm.openInEditorPath)
		if err := openInEditor(mm.openInEditorPath); err != nil {
			// 活动项目已切换成功，仅提示打开编辑器失败，不影响退出码
			fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
		}
	}
	return nil
}

// RunConfig 直接进入配置页面，q/esc 直接退出
func RunConfig(s *core.Solution) error {
	m := NewMainModel(s)
	m.directMode = true
	active := m.solution.ActiveProject()
	if active == nil {
		fmt.Println("No active project. Use 'pm tui' to select a project first.")
		return nil
	}
	m.page = PageConfig
	m.editingCfg = active.Config()
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

// RunBuild 增量构建（不清理）
func RunBuild(s *core.Solution) error {
	active := s.ActiveProject()
	if active == nil {
		return fmt.Errorf("no active project")
	}
	return active.Build(false)
}

// RunClean 清理当前活动项目的编译产物
func RunClean(s *core.Solution) error {
	active := s.ActiveProject()
	if active == nil {
		return fmt.Errorf("no active project")
	}
	return active.Clean()
}

// RunCleanRebuild 清理并重建
func RunCleanRebuild(s *core.Solution) error {
	active := s.ActiveProject()
	if active == nil {
		return fmt.Errorf("no active project")
	}
	if err := active.Clean(); err != nil {
		return err
	}
	return active.Build(false)
}
