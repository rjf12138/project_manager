package core

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// BuildMode 编译模式
type BuildMode string

const (
	BuildModeDebug   BuildMode = "debug"
	BuildModeRelease BuildMode = "release"
)

// GenerateType 生成文件类型
type GenerateType string

const (
	GenerateTypeExecutable GenerateType = "executable"
	GenerateTypeStaticLib  GenerateType = "static_lib"
	GenerateTypeSharedLib  GenerateType = "share_lib"
)

// LibType 库类型
type LibType string

const (
	LibTypeStatic LibType = "static"
	LibTypeShared LibType = "shared"
)

// ===================== 依赖项 =====================

// Dependency 项目依赖的包
type Dependency struct {
	Name    string  `json:"name"`
	Version string  `json:"version"`
	LibType LibType `json:"lib_type,omitempty"`
}

// DependencyBackup 依赖版本快照，由 pm deps update 在修改项目前写入，
// 供 pm deps rollback 恢复到更新前的版本。
type DependencyBackup struct {
	Version      int          `json:"version"`
	CreatedAt    time.Time    `json:"created_at"`
	Reason       string       `json:"reason,omitempty"`
	Dependencies []Dependency `json:"dependencies"`
}

// ProjectDependencies 项目依赖集合
type ProjectDependencies struct {
	Libs    []string `json:"libs"`
	LibDirs []string `json:"lib_dirs"`
	IncDirs []string `json:"inc_dirs"`
	SrcDirs []string `json:"src_dirs"`
}

// ===================== 构建选项 =====================

// BuildModeOptions 单个构建模式的选项
type BuildModeOptions struct {
	Defines      []string `json:"defines"`
	Optimization string   `json:"optimization"`
	ExtraFlags   []string `json:"extra_flags,omitempty"`
}

// BuildOptions 构建选项
type BuildOptions struct {
	Debug   BuildModeOptions `json:"debug"`
	Release BuildModeOptions `json:"release"`
}

// GoOptions Go 项目的构建选项（build_system == "go" 时生效）
type GoOptions struct {
	ModuleDir string   `json:"module_dir,omitempty"` // go.mod 所在目录（相对项目根，缺省项目根）
	Entry     string   `json:"entry,omitempty"`      // go build 的包路径（相对 module_dir），如 ./main、.
	BuildTags []string `json:"build_tags,omitempty"` // -tags 列表
	ExtraArgs []string `json:"extra_args,omitempty"` // 追加到 go build 参数
	LDFlags   string   `json:"ldflags,omitempty"`    // 追加到 -ldflags（release 默认还会加 -s -w）
}

// ===================== 构建目标 =====================

// Target 构建目标定义
type Target struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"` // "executable" or "library"
	SourceFiles []string `json:"source_files,omitempty"`
	LinkLibs    []string `json:"link_libraries,omitempty"`
}

// ===================== 项目配置 =====================

// ProjectConfig 项目核心配置（对应 .pmconfig/config.json）
type ProjectConfig struct {
	Name             string              `json:"name"`
	Version          string              `json:"version"`
	Path             string              `json:"path,omitempty"`
	UUID             string              `json:"uuid"`
	BuildSystem      string              `json:"build_system"`
	CMakeMinimum     string              `json:"cmake_minimum_version"`
	Language         string              `json:"language"`
	CXXStandard      int                 `json:"cxx_standard"`
	SourceDirs       []string            `json:"source_dirs"`
	IncludeDirs      []string            `json:"include_dirs"`
	ExternIncDir     string              `json:"extern_inc_dir"`
	LibDir           string              `json:"lib_dir"`
	OutputDir        string              `json:"output_dir"`
	MainFile         string              `json:"main_file,omitempty"`
	RunArgs          string              `json:"run_args,omitempty"`
	BuildMode        BuildMode           `json:"build_mode"`
	GenerateType     GenerateType        `json:"generate_type"`
	Dependencies     []Dependency        `json:"dependencies"`
	LegacyDeps       ProjectDependencies `json:"deps,omitempty"`
	BuildOptions     BuildOptions        `json:"build_options"`
	Targets          []Target            `json:"targets"`
	ExtraIncludeDirs []string            `json:"extra_include_dirs,omitempty"`
	ExtraLibDirs     []string            `json:"extra_lib_dirs,omitempty"`

	// Go Go 项目专属配置（build_system == "go" 时生效）
	Go *GoOptions `json:"go,omitempty"`

	// TargetPlatform 目标平台（<os>-<arch>）；留空表示宿主平台。
	TargetPlatform string `json:"target_platform,omitempty"`
	// Platforms 声明多平台（启用 lib/<platform>/<mode> 与 output/<platform>/<mode> 分层目录）。
	// 留空时保持单平台布局，与旧项目完全兼容。
	Platforms []string `json:"platforms,omitempty"`
	// Toolchains 自定义 CMake 工具链文件（平台 → 相对项目根/绝对路径），
	// 例如 {"windows-amd64": "cmake/mingw.cmake"}。优先于内置工具链探测。
	Toolchains map[string]string `json:"toolchains,omitempty"`
}

// ===================== 项目目录信息 =====================

// ProjectDirInfo 标准项目目录布局
type ProjectDirInfo struct {
	Root             string
	Config           string // legacy 配置目录（旧版 .pmproject 位置，仅用于兼容读取）
	Doc              string
	ExternInc        string
	Inc              string
	LibDebug         string
	LibRelease       string
	Main             string
	OutputDebugBin   string
	OutputDebugLib   string
	OutputReleaseBin string
	OutputReleaseLib string
	Src              string
}

// ===================== Project =====================

// Project 表示单个 C++ 项目的生命周期管理
type Project struct {
	cfg     ProjectConfig
	dirInfo ProjectDirInfo
	loaded  bool
}

// NewProject 创建空的 Project 实例
func NewProject() *Project {
	return &Project{}
}

// Config 获取项目配置
func (p *Project) Config() ProjectConfig {
	return p.cfg
}

// SetBuildModeInMemory 仅修改内存中的构建模式，不写回配置文件（解决方案配置覆盖用）
func (p *Project) SetBuildModeInMemory(mode BuildMode) {
	if mode != "" {
		p.cfg.BuildMode = mode
	}
}

// SetRunArgsInMemory 仅修改内存中的运行参数，不写回配置文件
func (p *Project) SetRunArgsInMemory(args string) {
	p.cfg.RunArgs = args
}

// DirInfo 获取目录信息
func (p *Project) DirInfo() ProjectDirInfo {
	return p.dirInfo
}

// IsLoaded 是否已加载
func (p *Project) IsLoaded() bool {
	return p.loaded
}

// BuildSystemOf 返回配置对应的构建系统："" / "cmake" → "cmake"；"go" → "go"。
func BuildSystemOf(cfg ProjectConfig) string {
	s := strings.ToLower(strings.TrimSpace(cfg.BuildSystem))
	if s == "" {
		return "cmake"
	}
	return s
}

// BuildSystem 返回项目的构建系统
func (p *Project) BuildSystem() string {
	return BuildSystemOf(p.cfg)
}

// GoOptions 返回 Go 项目配置（未配置时为零值）
func (p *Project) GoOptions() GoOptions {
	if p.cfg.Go == nil {
		return GoOptions{}
	}
	return *p.cfg.Go
}

// goModuleDir 返回 Go 模块所在目录（go.module_dir，缺省项目根）
func (p *Project) goModuleDir() string {
	dir := strings.TrimSpace(p.GoOptions().ModuleDir)
	if dir == "" {
		return p.dirInfo.Root
	}
	dir = filepath.FromSlash(dir)
	if filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(p.dirInfo.Root, dir)
}

// ===================== 平台维度 =====================

// PlatformLayoutEnabled 报告项目是否启用按平台分层的目录（配置了 platforms）。
func (p *Project) PlatformLayoutEnabled() bool {
	return len(p.cfg.Platforms) > 0
}

// TargetPlatform 返回项目当前目标平台（规范化）；未设置时为宿主平台。
func (p *Project) TargetPlatform() string {
	if norm := normalizePlatformOrEmpty(p.cfg.TargetPlatform); norm != "" {
		return norm
	}
	return HostPlatform()
}

// SupportedPlatforms 返回项目声明的平台列表（规范化后，过滤空项）。
func (p *Project) SupportedPlatforms() []string {
	out := make([]string, 0, len(p.cfg.Platforms))
	for _, raw := range p.cfg.Platforms {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if norm := normalizePlatformOrEmpty(raw); norm != "" {
			out = append(out, norm)
		} else {
			out = append(out, raw)
		}
	}
	return out
}

// EffectiveBuildPlatform 解析并校验本次构建/清理的目标平台：
//   - platform 为空时使用项目 target_platform（缺省宿主平台）；
//   - 项目声明了 platforms 时目标平台必须在列表中；
//   - 未声明 platforms 时保持单平台目录，但仍允许指定目标平台（用于交叉编译）。
func (p *Project) EffectiveBuildPlatform(platform string) (string, error) {
	return p.resolveBuildPlatform(platform)
}

func (p *Project) resolveBuildPlatform(platform string) (string, error) {
	if strings.TrimSpace(platform) == "" {
		if raw := strings.TrimSpace(p.cfg.TargetPlatform); raw != "" {
			norm, err := NormalizePlatform(raw)
			if err != nil {
				return "", fmt.Errorf("invalid target_platform %q in project config: %w", raw, err)
			}
			platform = norm
		} else {
			platform = HostPlatform()
		}
	} else {
		norm, err := NormalizePlatform(platform)
		if err != nil {
			return "", err
		}
		platform = norm
	}

	if p.PlatformLayoutEnabled() {
		supported := p.SupportedPlatforms()
		for _, sup := range supported {
			if sup == platform {
				return platform, nil
			}
		}
		return "", fmt.Errorf("platform %s is not declared in project platforms (supported: %s)",
			platform, strings.Join(supported, ", "))
	}

	// 未声明 platforms 的项目保持单平台目录；显式目标平台仍可用于交叉编译。
	return platform, nil
}

// projectRoot 返回项目根目录
func (p *Project) projectRoot() string {
	if p.dirInfo.Root != "" {
		return p.dirInfo.Root
	}
	return p.cfg.Path
}

// libBaseDir 返回依赖库根目录（配置 lib_dir，缺省 <root>/lib）
func (p *Project) libBaseDir() string {
	name := strings.TrimSpace(p.cfg.LibDir)
	if name == "" {
		name = "lib"
	}
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(p.projectRoot(), name)
}

// outputBaseDir 返回构建产物根目录（配置 output_dir，缺省 <root>/output）
func (p *Project) outputBaseDir() string {
	name := strings.TrimSpace(p.cfg.OutputDir)
	if name == "" {
		name = "output"
	}
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(p.projectRoot(), name)
}

func (p *Project) platformDirName(platform string) string {
	if strings.TrimSpace(platform) == "" {
		return p.TargetPlatform()
	}
	if norm := normalizePlatformOrEmpty(platform); norm != "" {
		return norm
	}
	return platform
}

// LibDir 返回指定平台/构建模式下的依赖库目录：
// 单平台项目 lib/<mode>；声明了 platforms 的项目 lib/<platform>/<mode>。
func (p *Project) LibDir(platform string, mode BuildMode) string {
	if p.PlatformLayoutEnabled() {
		return filepath.Join(p.libBaseDir(), p.platformDirName(platform), string(mode))
	}
	return filepath.Join(p.libBaseDir(), string(mode))
}

// OutputBinDir 返回指定平台/构建模式下的可执行文件输出目录：
// 单平台 output/<mode>/bin；多平台 output/<platform>/<mode>/bin。
func (p *Project) OutputBinDir(platform string, mode BuildMode) string {
	return filepath.Join(p.outputModeDir(platform, mode), "bin")
}

// OutputLibDir 返回指定平台/构建模式下的库输出目录：
// 单平台 output/<mode>/lib；多平台 output/<platform>/<mode>/lib。
func (p *Project) OutputLibDir(platform string, mode BuildMode) string {
	return filepath.Join(p.outputModeDir(platform, mode), "lib")
}

func (p *Project) outputModeDir(platform string, mode BuildMode) string {
	base := p.outputBaseDir()
	if p.PlatformLayoutEnabled() {
		base = filepath.Join(base, p.platformDirName(platform))
	}
	return filepath.Join(base, string(mode))
}

// BuildDir 返回 CMake 构建目录：单平台 build/；多平台 build/<platform>/。
func (p *Project) BuildDir(platform string) string {
	base := filepath.Join(p.projectRoot(), "build")
	if p.PlatformLayoutEnabled() {
		return filepath.Join(base, p.platformDirName(platform))
	}
	return base
}

// targetLibDirs 返回当前目标平台 debug/release 两个依赖库目录。
func (p *Project) targetLibDirs() []string {
	platform := p.TargetPlatform()
	return []string{
		p.LibDir(platform, BuildModeDebug),
		p.LibDir(platform, BuildModeRelease),
	}
}

// PackageTarget 返回当前项目的包安装目标目录
func (p *Project) PackageTarget() PackageTarget {
	return p.PackageTargetForPlatform("")
}

// PackageTargetForPlatform 返回按指定目标平台的包安装目标目录（空串使用项目目标平台）
func (p *Project) PackageTargetForPlatform(platform string) PackageTarget {
	if strings.TrimSpace(platform) == "" {
		platform = p.TargetPlatform()
	} else if norm := normalizePlatformOrEmpty(platform); norm != "" {
		platform = norm
	}
	return PackageTarget{
		Root:       p.projectRoot(),
		ExternInc:  p.dirInfo.ExternInc,
		LibDebug:   p.LibDir(platform, BuildModeDebug),
		LibRelease: p.LibDir(platform, BuildModeRelease),
		BuildMode:  p.cfg.BuildMode,
		Platform:   platform,
	}
}

// AddDependency 向项目配置添加/更新依赖并保存
func (p *Project) AddDependency(dep Dependency) error {
	cfg := p.Config()
	cfg.Dependencies = mergeDependency(cfg.Dependencies, dep)
	return p.SaveConfig(cfg)
}

// RemoveDependencyByName 从项目配置移除依赖（同时移除同名链接库）
func (p *Project) RemoveDependencyByName(name string) error {
	cfg := p.Config()
	cfg.Dependencies = removeDependency(cfg.Dependencies, name)
	cfg.LegacyDeps.Libs = removeString(cfg.LegacyDeps.Libs, name)
	return p.SaveConfig(cfg)
}

// UninstallDependency 卸载依赖：移除配置声明，并清理安装时复制进项目的文件：
//   - extern_inc/<pkg>/（含登记的额外头文件目录）
//   - lib/<pkg>/（非约定布局的额外库目录）
//   - lib/<mode>/ 下由该包 link_libs 引入的库文件
//   - deps.inc_dirs / deps.lib_dirs / deps.libs 中属于该包的条目
//
// 仍被其它依赖声明的库会保留；某个剩余依赖的元数据已不可获取时保守处理，不删库文件。
// 返回被删除的路径列表（用于向用户展示）。
func (p *Project) UninstallDependency(name string) ([]string, error) {
	if !p.loaded {
		return nil, fmt.Errorf("project not loaded")
	}

	cfg := p.Config()
	target := findDependency(cfg.Dependencies, name)
	if target == nil {
		return nil, fmt.Errorf("dependency %s not found", name)
	}

	pm := NewPackageManager()

	// 该包引入的链接库名（元数据取不到时退回包名，符合 lib<name> 惯例）
	platform := p.TargetPlatform()
	removedLibs := []string{name}
	if m := pm.ManifestOf(target.Name, target.Version); m != nil {
		if libs := m.LinkLibsForPlatform(platform); len(libs) > 0 {
			removedLibs = libs
		}
	}

	// 移除依赖声明、不再需要的库名与目录条目
	cfg.Dependencies = removeDependency(cfg.Dependencies, name)
	cfg.LegacyDeps.Libs = removeString(cfg.LegacyDeps.Libs, name)
	orphanLibs := p.staleLibs(&cfg, name, removedLibs, nil, pm, platform)
	removed := p.prunePackageDirs(&cfg, name, nil)

	if err := p.SaveConfig(cfg); err != nil {
		return removed, err
	}

	// 头文件目录
	incDir := filepath.Join(p.dirInfo.ExternInc, name)
	if fi, err := os.Stat(incDir); err == nil && fi.IsDir() {
		if err := os.RemoveAll(incDir); err != nil {
			return removed, fmt.Errorf("failed to remove installed headers %s: %w", incDir, err)
		}
		removed = append(removed, incDir)
	}

	// 只属于该包的库文件
	for _, lib := range orphanLibs {
		for _, dir := range p.targetLibDirs() {
			for _, file := range LibraryFiles(dir, lib) {
				if err := os.Remove(file); err != nil {
					return removed, fmt.Errorf("failed to remove library %s: %w", file, err)
				}
				removed = append(removed, file)
			}
		}
	}

	return removed, nil
}

// applyInstallResults 把安装结果登记进项目配置。
// 升级（或重装）时先清理旧版本留下的库文件与目录条目，避免旧内容残留。
func (p *Project) applyInstallResults(results []InstallResult, pm *PackageManager) error {
	cfg := p.Config()

	for _, res := range results {
		name := res.Manifest.Name
		platform := res.Platform
		if platform == "" {
			platform = p.TargetPlatform()
		}
		libDirs := []string{p.LibDir(platform, BuildModeDebug), p.LibDir(platform, BuildModeRelease)}

		// 升级：旧版本声明的库名，若新版本不再声明、其它依赖也不需要，则清理
		if old := findDependency(cfg.Dependencies, name); old != nil {
			oldLibs := []string{name}
			if m := pm.ManifestOf(old.Name, old.Version); m != nil {
				if libs := m.LinkLibsForPlatform(platform); len(libs) > 0 {
					oldLibs = libs
				}
			}
			newLibs := res.Manifest.LinkLibsForPlatform(platform)
			orphans := p.staleLibs(&cfg, name, oldLibs, newLibs, pm, platform)
			for _, lib := range orphans {
				for _, dir := range libDirs {
					for _, file := range LibraryFiles(dir, lib) {
						os.Remove(file)
					}
				}
			}
		}

		cfg.Dependencies = mergeDependency(cfg.Dependencies, Dependency{
			Name:    name,
			Version: res.Manifest.Version,
			LibType: res.Manifest.LibType,
		})

		// 旧版本登记、新版本不再提供的额外目录要清掉
		keepDirs := make([]string, 0, len(res.IncludeDirs)+len(res.LibDirs))
		keepDirs = append(keepDirs, res.IncludeDirs...)
		keepDirs = append(keepDirs, res.LibDirs...)
		p.prunePackageDirs(&cfg, name, keepDirs)

		cfg.LegacyDeps.Libs = appendUnique(cfg.LegacyDeps.Libs, res.Manifest.LinkLibsForPlatform(platform)...)
		cfg.LegacyDeps.IncDirs = appendUnique(cfg.LegacyDeps.IncDirs, res.IncludeDirs...)
		cfg.LegacyDeps.LibDirs = appendUnique(cfg.LegacyDeps.LibDirs, res.LibDirs...)
	}

	return p.SaveConfig(cfg)
}

// staleLibs 返回「旧版本引入、但新版本不再需要、其它依赖也不需要」的库名，
// 并把它们从 deps.libs 中移除。newLibs 为 nil 表示该包被整体卸载。
func (p *Project) staleLibs(cfg *ProjectConfig, pkgName string, oldLibs, newLibs []string, pm *PackageManager, platform string) []string {
	keep := make(map[string]bool, len(newLibs))
	for _, lib := range newLibs {
		keep[lib] = true
	}

	// 其它依赖仍然需要的库名
	uncertain := false
	for _, d := range cfg.Dependencies {
		if d.Name == pkgName {
			continue
		}
		m := pm.ManifestOf(d.Name, d.Version)
		if m == nil {
			uncertain = true
			continue
		}
		for _, lib := range m.LinkLibsForPlatform(platform) {
			keep[lib] = true
		}
	}
	if uncertain {
		// 无法确认剩余依赖需要什么，配置里现有的库名一律保留
		for _, lib := range cfg.LegacyDeps.Libs {
			keep[lib] = true
		}
	}

	var stale []string
	for _, lib := range oldLibs {
		if keep[lib] {
			continue
		}
		stale = append(stale, lib)
		cfg.LegacyDeps.Libs = removeString(cfg.LegacyDeps.Libs, lib)
	}
	return stale
}

// prunePackageDirs 移除属于该包、但不在 keep 中的 extra 目录（连同磁盘目录），
// 返回被删除的路径。keep 为空表示该包的目录全部移除（卸载场景）。
//
// 约定：包引入的目录一律位于 extern_inc/<pkg>/ 或 lib/<pkg>/ 之下，据此识别归属；
// 最后顺带清理空的容器目录，避免留下 lib/<pkg>/ 这种空壳。
func (p *Project) prunePackageDirs(cfg *ProjectConfig, name string, keep []string) []string {
	keepSet := make(map[string]bool, len(keep))
	for _, d := range keep {
		keepSet[filepath.ToSlash(d)] = true
	}

	prefixes := []string{
		filepath.Join(p.dirInfo.ExternInc, name) + string(os.PathSeparator),
		filepath.Join(p.dirInfo.Root, "lib", name) + string(os.PathSeparator),
	}

	var removed []string
	filter := func(list []string) []string {
		kept := make([]string, 0, len(list))
		for _, dir := range list {
			abs := filepath.Join(p.dirInfo.Root, filepath.FromSlash(dir))
			owned := false
			for _, prefix := range prefixes {
				if strings.HasPrefix(abs, prefix) {
					owned = true
					break
				}
			}
			if !owned || keepSet[filepath.ToSlash(dir)] {
				kept = append(kept, dir)
				continue
			}
			if err := os.RemoveAll(abs); err == nil {
				removed = append(removed, abs)
			}
		}
		return kept
	}

	cfg.LegacyDeps.IncDirs = filter(cfg.LegacyDeps.IncDirs)
	cfg.LegacyDeps.LibDirs = filter(cfg.LegacyDeps.LibDirs)

	if dir := filepath.Join(p.dirInfo.Root, "lib", name); dirExists(dir) {
		if err := os.Remove(dir); err == nil {
			removed = append(removed, dir)
		}
	}

	return removed
}

// DependencyStatus 返回依赖在项目中的安装状态：
// installed / headers-only / libs-only / missing。
// 按该依赖自己的文件判断，库文件名以包 manifest 的 link_libs 为准（取不到时退回包名）。
func (p *Project) DependencyStatus(pm *PackageManager, d Dependency) string {
	hasHeaders := false
	if fi, err := os.Stat(filepath.Join(p.dirInfo.ExternInc, d.Name)); err == nil && fi.IsDir() {
		hasHeaders = true
	}

	libNames := []string{d.Name}
	if pm != nil {
		if m := pm.ManifestOf(d.Name, d.Version); m != nil && len(m.LinkLibs) > 0 {
			libNames = m.LinkLibs
		}
	}

	hasLibs := false
	libDirs := p.targetLibDirs()
	for _, lib := range libNames {
		for _, dir := range libDirs {
			if HasLibrary(dir, lib) {
				hasLibs = true
				break
			}
		}
		if hasLibs {
			break
		}
	}

	switch {
	case hasHeaders && hasLibs:
		return "installed"
	case hasHeaders:
		return "headers-only"
	case hasLibs:
		return "libs-only"
	default:
		return "missing"
	}
}

// AddLinkLibs 向项目配置追加需要链接的库（去重）
func (p *Project) AddLinkLibs(libs ...string) error {
	cfg := p.Config()
	cfg.LegacyDeps.Libs = appendUnique(cfg.LegacyDeps.Libs, libs...)
	return p.SaveConfig(cfg)
}

// RemoveLinkLibs 从项目配置移除链接库
func (p *Project) RemoveLinkLibs(libs ...string) error {
	cfg := p.Config()
	for _, l := range libs {
		cfg.LegacyDeps.Libs = removeString(cfg.LegacyDeps.Libs, l)
	}
	return p.SaveConfig(cfg)
}

// fillDirInfo 填充目录信息
func (p *Project) fillDirInfo(projPath string) {
	p.dirInfo = ProjectDirInfo{
		Root:             projPath,
		Config:           filepath.Join(projPath, "config"),
		Doc:              filepath.Join(projPath, "doc"),
		ExternInc:        filepath.Join(projPath, "extern_inc"),
		Inc:              filepath.Join(projPath, "inc"),
		LibDebug:         filepath.Join(projPath, "lib", "debug"),
		LibRelease:       filepath.Join(projPath, "lib", "release"),
		Main:             filepath.Join(projPath, "main"),
		OutputDebugBin:   filepath.Join(projPath, "output", "debug", "bin"),
		OutputDebugLib:   filepath.Join(projPath, "output", "debug", "lib"),
		OutputReleaseBin: filepath.Join(projPath, "output", "release", "bin"),
		OutputReleaseLib: filepath.Join(projPath, "output", "release", "lib"),
		Src:              filepath.Join(projPath, "src"),
	}
}

// ConfigDirName 项目配置目录名（位于项目根目录）
const ConfigDirName = ".pmconfig"

// ConfigFileName 主配置文件名（位于 .pmconfig/ 目录）
const ConfigFileName = "config.json"

// 构建前后脚本文件名（位于 .pmconfig/ 目录，存在即执行）
const (
	PreBuildScriptName  = "pre_build.sh"
	PostBuildScriptName = "post_build.sh"
)

// LegacyConfigFileName 旧版项目配置文件名（位于 config/ 目录）
const LegacyConfigFileName = ".pmproject"

// projectConfigDir 返回项目的配置目录：<root>/.pmconfig
func projectConfigDir(projPath string) string {
	return filepath.Join(projPath, ConfigDirName)
}

// projectConfigPath 返回主配置文件路径：<root>/.pmconfig/config.json
func projectConfigPath(projPath string) string {
	return filepath.Join(projectConfigDir(projPath), ConfigFileName)
}

// legacyProjectConfigPath 返回旧版配置文件路径：<root>/config/.pmproject
func legacyProjectConfigPath(projPath string) string {
	return filepath.Join(projPath, "config", LegacyConfigFileName)
}

// configDir 返回当前项目的配置目录
func (p *Project) configDir() string {
	return projectConfigDir(p.dirInfo.Root)
}

// configFilePath 返回当前项目主配置文件路径
func (p *Project) configFilePath() string {
	return projectConfigPath(p.dirInfo.Root)
}

// readConfigData 按优先级读取项目配置内容：
//  1. <root>/.pmconfig/config.json（当前格式）
//  2. <root>/.pmconfig（早期单文件格式，兼容）
//  3. <root>/config/.pmproject（旧版位置，兼容）
func readConfigData(projPath string) ([]byte, string, error) {
	cfgPath := projectConfigPath(projPath)
	if data, err := os.ReadFile(cfgPath); err == nil {
		return data, cfgPath, nil
	}
	singleFile := projectConfigDir(projPath)
	if data, err := os.ReadFile(singleFile); err == nil {
		return data, singleFile, nil
	}
	legacyPath := legacyProjectConfigPath(projPath)
	if data, err := os.ReadFile(legacyPath); err == nil {
		return data, legacyPath, nil
	}
	return nil, cfgPath, fmt.Errorf("config file not found: %s", cfgPath)
}

// generateUUID 生成一个简单的 UUID v4 风格字符串
func generateUUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// DefaultConfig 创建默认配置
func DefaultConfig(name, path string) ProjectConfig {
	return ProjectConfig{
		Name:         name,
		Version:      "0.1.0",
		Path:         path,
		UUID:         generateUUID(),
		BuildSystem:  "cmake",
		CMakeMinimum: "3.10",
		Language:     "CXX",
		CXXStandard:  17,
		SourceDirs:   []string{"src"},
		IncludeDirs:  []string{"inc"},
		ExternIncDir: "extern_inc",
		LibDir:       "lib",
		OutputDir:    "output",
		MainFile:     "main.cc",
		BuildMode:    BuildModeDebug,
		GenerateType: GenerateTypeExecutable,
		Dependencies: []Dependency{},
		BuildOptions: BuildOptions{
			Debug: BuildModeOptions{
				Defines:      []string{"DEBUG"},
				Optimization: "-O0",
			},
			Release: BuildModeOptions{
				Defines:      []string{"NDEBUG"},
				Optimization: "-O3",
			},
		},
		Targets: []Target{
			{
				Name:        name,
				Type:        "executable",
				SourceFiles: []string{"main/main.cc"},
			},
		},
	}
}

// DefaultGoConfig 创建 Go 项目的默认配置
func DefaultGoConfig(name, path string) ProjectConfig {
	return ProjectConfig{
		Name:         name,
		Version:      "0.1.0",
		Path:         path,
		UUID:         generateUUID(),
		BuildSystem:  "go",
		Language:     "GO",
		SourceDirs:   []string{"."},
		IncludeDirs:  []string{"inc"},
		ExternIncDir: "extern_inc",
		LibDir:       "lib",
		OutputDir:    "output",
		MainFile:     "main.go",
		BuildMode:    BuildModeDebug,
		GenerateType: GenerateTypeExecutable,
		Dependencies: []Dependency{},
		Go:           &GoOptions{Entry: "./main"},
	}
}

// ===================== 创建项目 =====================

// CreateProject 在指定路径下创建项目骨架和默认配置（默认 C++ / CMake 项目）
func CreateProject(projName, parentPath string) (string, error) {
	return CreateProjectWithType(projName, parentPath, "")
}

// CreateProjectWithType 创建指定类型的新项目："cpp"（默认，CMake）或 "go"。
func CreateProjectWithType(projName, parentPath, projectType string) (string, error) {
	kind := strings.ToLower(strings.TrimSpace(projectType))
	if kind == "" {
		kind = "cpp"
	}
	if kind != "cpp" && kind != "go" {
		return "", fmt.Errorf("unsupported project type %q (expected cpp or go)", projectType)
	}

	cleanPath := strings.TrimRight(parentPath, "/")
	if cleanPath == "" {
		cleanPath = "."
	}

	// 统一使用绝对路径，保证项目路径与当前工作目录无关
	absParent, err := filepath.Abs(cleanPath)
	if err != nil {
		return "", fmt.Errorf("failed to resolve parent directory: %w", err)
	}
	fullPath := filepath.Join(absParent, projName)

	if err := os.MkdirAll(absParent, 0755); err != nil {
		return "", fmt.Errorf("failed to create parent directory: %w", err)
	}

	if _, err := os.Stat(fullPath); err == nil {
		return "", fmt.Errorf("project directory already exists: %s", fullPath)
	}

	proj := NewProject()
	proj.fillDirInfo(fullPath)

	if err := proj.createDirStructure(); err != nil {
		return "", fmt.Errorf("failed to create directory structure: %w", err)
	}

	if kind == "go" {
		if err := proj.writeGoMod(projName); err != nil {
			return "", fmt.Errorf("failed to write go.mod: %w", err)
		}
		if err := proj.writeGoMainTemplate(); err != nil {
			return "", fmt.Errorf("failed to write default main file: %w", err)
		}
		proj.cfg = DefaultGoConfig(projName, fullPath)
	} else {
		// 生成默认入口文件，保证新建项目开箱即可构建
		if err := proj.writeMainTemplate(); err != nil {
			return "", fmt.Errorf("failed to write default main file: %w", err)
		}
		proj.cfg = DefaultConfig(projName, fullPath)
	}

	if err := proj.writeConfig(); err != nil {
		return "", fmt.Errorf("failed to write config: %w", err)
	}

	return fullPath, nil
}

// createDirStructure 创建标准目录结构
func (p *Project) createDirStructure() error {
	// 不再创建 config/ 目录：项目配置位于根目录的 .pmconfig/ 目录，
	// 避免占用项目自己的 config 目录。
	dirs := []string{
		p.dirInfo.Doc,
		p.dirInfo.ExternInc,
		p.dirInfo.Inc,
		p.dirInfo.Main,
		p.dirInfo.Src,
		p.dirInfo.LibDebug,
		p.dirInfo.LibRelease,
		p.dirInfo.OutputDebugBin,
		p.dirInfo.OutputDebugLib,
		p.dirInfo.OutputReleaseBin,
		p.dirInfo.OutputReleaseLib,
	}

	for _, d := range dirs {
		if err := os.MkdirAll(d, 0755); err != nil {
			return fmt.Errorf("failed to create %s: %w", d, err)
		}
	}
	return nil
}

// writeMainTemplate 写入默认的 main/main.cc（若不存在）
func (p *Project) writeMainTemplate() error {
	mainFile := filepath.Join(p.dirInfo.Main, "main.cc")
	if _, err := os.Stat(mainFile); err == nil {
		return nil // 已存在，不覆盖
	}

	content := fmt.Sprintf(`#include <iostream>

int main(int argc, char* argv[]) {
    std::cout << "Hello from %s!" << std::endl;
    return 0;
}
`, filepath.Base(p.dirInfo.Root))

	return os.WriteFile(mainFile, []byte(content), 0644)
}

// writeGoMod 写入默认 go.mod（已存在则不覆盖）
func (p *Project) writeGoMod(moduleName string) error {
	path := filepath.Join(p.dirInfo.Root, "go.mod")
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if strings.TrimSpace(moduleName) == "" {
		moduleName = filepath.Base(p.dirInfo.Root)
	}
	content := fmt.Sprintf("module %s\n\ngo %s\n", moduleName, detectGoModVersion())
	return os.WriteFile(path, []byte(content), 0644)
}

// detectGoModVersion 返回写入 go.mod 的 Go 版本（取本机 go version 的 major.minor）
func detectGoModVersion() string {
	out, err := exec.Command("go", "version").Output()
	if err == nil {
		fields := strings.Fields(string(out))
		if len(fields) >= 3 && strings.HasPrefix(fields[2], "go") {
			v := strings.TrimPrefix(fields[2], "go")
			parts := strings.Split(v, ".")
			if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
				return parts[0] + "." + parts[1]
			}
		}
	}
	return "1.21"
}

// writeGoMainTemplate 写入默认的 main/main.go（若不存在）
func (p *Project) writeGoMainTemplate() error {
	if err := os.MkdirAll(p.dirInfo.Main, 0755); err != nil {
		return err
	}
	mainFile := filepath.Join(p.dirInfo.Main, "main.go")
	if _, err := os.Stat(mainFile); err == nil {
		return nil // 已存在，不覆盖
	}
	content := fmt.Sprintf(`package main

import "fmt"

func main() {
	fmt.Println("Hello from %s!")
}
`, filepath.Base(p.dirInfo.Root))
	return os.WriteFile(mainFile, []byte(content), 0644)
}

// ===================== 加载项目 =====================

// LoadProject 从已有项目路径加载。
// 配置读取优先级：
//  1. <root>/.pmconfig/config.json（当前格式）
//  2. <root>/.pmconfig（早期单文件格式，兼容）
//  3. <root>/config/.pmproject（旧版位置，兼容）
//
// 保存配置时统一写入 .pmconfig/config.json。
func LoadProject(projPath string) (*Project, error) {
	info, err := os.Stat(projPath)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("project path does not exist: %s", projPath)
	}

	proj := NewProject()
	proj.fillDirInfo(projPath)

	data, _, err := readConfigData(projPath)
	if err != nil {
		// 没有 pm 配置但存在 go.mod：按 Go 项目自动生成默认配置
		if _, statErr := os.Stat(filepath.Join(projPath, "go.mod")); statErr != nil {
			return nil, err
		}
		cfg := DefaultGoConfig(filepath.Base(projPath), projPath)
		cfg.Go = &GoOptions{Entry: "."}
		proj.cfg = cfg
		proj.loaded = true
		if werr := proj.writeConfig(); werr != nil {
			return nil, fmt.Errorf("failed to write default go project config: %w", werr)
		}
		return proj, nil
	}

	var cfg ProjectConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	cfg.Path = projPath
	proj.cfg = cfg
	proj.loaded = true

	return proj, nil
}

// ===================== 保存配置 =====================

// SaveConfig 保存配置到文件。
// 单目标时把 targets[0].type 同步为 generate_type，保证配置文件内部一致
// （多目标配置由 targets 决定类型，generate_type 不参与）。
func (p *Project) SaveConfig(cfg ProjectConfig) error {
	if len(cfg.Targets) == 1 {
		if typ, ok := targetTypeFromGenerateType(cfg.GenerateType); ok {
			cfg.Targets[0].Type = typ
		}
	}
	p.cfg = cfg
	return p.writeConfig()
}

func (p *Project) writeConfig() error {
	cfgDir := p.configDir()

	// 兼容早期单文件格式 .pmconfig：内容已加载到内存，保存时替换为目录格式
	if fi, err := os.Stat(cfgDir); err == nil && !fi.IsDir() {
		if err := os.Remove(cfgDir); err != nil {
			return err
		}
	}

	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(p.cfg, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(p.configFilePath(), data, 0644)
}

// ===================== 依赖快照（回退） =====================

const dependencyBackupVersion = 1

// DependencyBackupPath 返回依赖快照文件路径。
// 正常项目为 <.pmconfig>/deps_backup.json；兼容旧版单文件 .pmconfig。
func (p *Project) DependencyBackupPath() string {
	dir := p.configDir()
	if fi, err := os.Stat(dir); err == nil && !fi.IsDir() {
		return filepath.Join(p.dirInfo.Root, ".deps_backup.json")
	}
	return filepath.Join(dir, "deps_backup.json")
}

// SaveDependencyBackup 把当前依赖列表写入快照。
func (p *Project) SaveDependencyBackup(reason string) error {
	if !p.loaded {
		return fmt.Errorf("project not loaded")
	}

	backup := DependencyBackup{
		Version:      dependencyBackupVersion,
		CreatedAt:    time.Now(),
		Reason:       reason,
		Dependencies: append([]Dependency(nil), p.cfg.Dependencies...),
	}
	data, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return err
	}

	path := p.DependencyBackupPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}

// LoadDependencyBackup 读取依赖快照。
func (p *Project) LoadDependencyBackup() (*DependencyBackup, error) {
	data, err := os.ReadFile(p.DependencyBackupPath())
	if err != nil {
		return nil, err
	}

	var backup DependencyBackup
	if err := json.Unmarshal(data, &backup); err != nil {
		return nil, fmt.Errorf("failed to parse dependency backup: %w", err)
	}
	if backup.Version != dependencyBackupVersion {
		return nil, fmt.Errorf("unsupported dependency backup version: %d", backup.Version)
	}
	return &backup, nil
}

// ===================== 构建 =====================

// Build 构建项目（cmake 输出直接打印到当前进程的标准输出）
func (p *Project) Build(rebuild bool) error {
	return p.BuildWithWriter(rebuild, os.Stdout, os.Stderr)
}

// BuildForPlatform 按指定目标平台构建（platform 为空时使用项目目标平台），
// cmake 输出直接打印到当前进程的标准输出。
func (p *Project) BuildForPlatform(platform string, rebuild bool) error {
	return p.BuildWithWriterForPlatform(platform, rebuild, os.Stdout, os.Stderr)
}

// BuildWithWriter 构建项目（使用项目目标平台），并把 cmake 的输出写入 out/errW。
func (p *Project) BuildWithWriter(rebuild bool, out, errW io.Writer) error {
	return p.BuildWithWriterForPlatform("", rebuild, out, errW)
}

// BuildWithWriterForPlatform 按指定目标平台构建项目，并把 cmake 的输出写入 out/errW。
// platform 为空时使用项目配置的 target_platform（缺省宿主平台）。
// 构建过程不会修改当前进程的工作目录，可安全地在后台 goroutine 中执行。
func (p *Project) BuildWithWriterForPlatform(platform string, rebuild bool, out, errW io.Writer) error {
	if !p.loaded {
		return fmt.Errorf("project not loaded")
	}
	if out == nil {
		out = io.Discard
	}
	if errW == nil {
		errW = io.Discard
	}

	targetPlatform, err := p.resolveBuildPlatform(platform)
	if err != nil {
		return err
	}

	if p.BuildSystem() == "go" {
		return p.buildGoForPlatform(targetPlatform, rebuild, out, errW)
	}

	cmakeContent := GenerateCMakeListsForPlatform(p.cfg, p.dirInfo, targetPlatform)
	cmakePath := filepath.Join(p.dirInfo.Root, "CMakeLists.txt")
	if err := os.WriteFile(cmakePath, []byte(cmakeContent), 0644); err != nil {
		return fmt.Errorf("failed to write CMakeLists.txt: %w", err)
	}

	buildDir := p.BuildDir(targetPlatform)
	if rebuild {
		os.RemoveAll(buildDir)
	}

	// 输出目录（多平台项目按平台分层；CMake 不会预先创建这些目录）
	for _, mode := range []BuildMode{BuildModeDebug, BuildModeRelease} {
		for _, dir := range []string{p.OutputBinDir(targetPlatform, mode), p.OutputLibDir(targetPlatform, mode)} {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return err
			}
		}
	}

	// 编译前脚本：.pmconfig/pre_build.*（存在则执行；失败中止构建）
	if err := p.runBuildScript("pre-build", PreBuildScriptName, out, errW); err != nil {
		return err
	}

	if err := os.MkdirAll(buildDir, 0755); err != nil {
		return err
	}

	buildType := "Debug"
	if p.cfg.BuildMode == BuildModeRelease {
		buildType = "Release"
	}

	generator := cmakeGenerator()
	var configureArgs []string
	if generator != "" {
		configureArgs = append(configureArgs, "-G", generator)
	}
	configureArgs = append(configureArgs, "-DCMAKE_BUILD_TYPE="+buildType)
	if p.PlatformLayoutEnabled() {
		configureArgs = append(configureArgs, "-DPM_TARGET_PLATFORM="+targetPlatform)
	}
	toolchainArgs, err := p.platformToolchainArgs(targetPlatform, buildDir)
	if err != nil {
		return err
	}
	configureArgs = append(configureArgs, toolchainArgs...)
	configureArgs = append(configureArgs, p.dirInfo.Root)
	if err := runArgv(buildDir, "cmake", configureArgs, out, errW); err != nil {
		return fmt.Errorf("cmake configuration failed: %w", err)
	}

	buildArgs := []string{"--build", "."}
	if cmakeIsMultiConfig(generator) {
		buildArgs = append(buildArgs, "--config", buildType)
	}
	if err := runArgv(buildDir, "cmake", buildArgs, out, errW); err != nil {
		return fmt.Errorf("cmake build failed: %w", err)
	}

	// 编译后脚本：.pmconfig/post_build.*（存在则执行，仅在编译成功后）
	if err := p.runBuildScript("post-build", PostBuildScriptName, out, errW); err != nil {
		return err
	}

	return nil
}

// buildGoForPlatform 使用 go 工具链构建 Go 项目。
// 输出到 output/<mode>/bin/<name>[.exe]（多平台项目按平台分层），并复用构建前后钩子。
func (p *Project) buildGoForPlatform(platform string, rebuild bool, out, errW io.Writer) error {
	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("go toolchain not found in PATH; install Go to build this project")
	}
	moduleDir := p.goModuleDir()
	if _, err := os.Stat(filepath.Join(moduleDir, "go.mod")); err != nil {
		return fmt.Errorf("go.mod not found in %s; run 'go mod init' in the module directory first", moduleDir)
	}

	mode := p.cfg.BuildMode
	if mode != BuildModeRelease {
		mode = BuildModeDebug
	}

	// 确保输出/库目录存在
	for _, m := range []BuildMode{BuildModeDebug, BuildModeRelease} {
		for _, dir := range []string{p.OutputBinDir(platform, m), p.OutputLibDir(platform, m)} {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return err
			}
		}
	}

	// 编译前脚本
	if err := p.runBuildScript("pre-build", PreBuildScriptName, out, errW); err != nil {
		return err
	}

	outName := p.cfg.Name
	if PlatformOS(platform) == PlatformWindows {
		outName += ".exe"
	}
	outPath := filepath.Join(p.OutputBinDir(platform, mode), outName)
	if rebuild {
		os.Remove(outPath)
	}

	opts := p.GoOptions()
	args := []string{"build", "-o", outPath}

	ldflags := strings.TrimSpace(opts.LDFlags)
	if p.cfg.BuildMode == BuildModeRelease {
		args = append(args, "-trimpath")
		if ldflags == "" {
			ldflags = "-s -w"
		} else {
			ldflags = "-s -w " + ldflags
		}
	}
	if ldflags != "" {
		args = append(args, "-ldflags", ldflags)
	}
	if p.cfg.BuildMode == BuildModeDebug {
		args = append(args, "-gcflags=all=-N -l")
	}
	if tags := normalizeBuildTags(opts.BuildTags); tags != "" {
		args = append(args, "-tags="+tags)
	}
	for _, extra := range opts.ExtraArgs {
		if extra = strings.TrimSpace(extra); extra != "" {
			args = append(args, extra)
		}
	}
	entry := strings.TrimSpace(opts.Entry)
	if entry == "" {
		entry = deriveGoEntry(p.cfg.MainFile)
	}
	args = append(args, entry)

	env := os.Environ()
	env = setEnvValue(env, "GOOS", PlatformOS(platform))
	if arch := PlatformArch(platform); arch != "" {
		env = setEnvValue(env, "GOARCH", arch)
	}
	// 交叉编译时默认关闭 CGO（纯 Go 可移植）；用户显式设置 CGO_ENABLED 时尊重用户环境
	if platform != HostPlatform() && strings.TrimSpace(os.Getenv("CGO_ENABLED")) == "" {
		env = setEnvValue(env, "CGO_ENABLED", "0")
	}

	cmd := exec.Command("go", args...)
	cmd.Dir = moduleDir
	cmd.Env = env
	cmd.Stdout = out
	cmd.Stderr = errW
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build failed: %w", err)
	}

	// 编译后脚本
	if err := p.runBuildScript("post-build", PostBuildScriptName, out, errW); err != nil {
		return err
	}
	return nil
}

// deriveGoEntry 从 main_file 推导 go build 的入口包路径
func deriveGoEntry(mainFile string) string {
	mainFile = strings.TrimSpace(mainFile)
	if mainFile == "" {
		return "."
	}
	dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(mainFile)))
	if dir == "." || dir == "" {
		return "."
	}
	return "./" + strings.TrimPrefix(dir, "./")
}

// normalizeBuildTags 把构建标签列表拼成逗号分隔的字符串
func normalizeBuildTags(tags []string) string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		for _, part := range strings.Split(t, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return strings.Join(out, ",")
}

// setEnvValue 设置环境变量（已存在则替换）
func setEnvValue(env []string, key, value string) []string {
	prefix := key + "="
	for i, e := range env {
		if strings.HasPrefix(e, prefix) {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

// platformToolchainArgs 返回交叉编译所需的 CMake 参数。
// 目标平台等于宿主时返回 nil；自定义 toolchains 配置优先；内置仅支持
// windows-*（自动探测 MinGW-w64 交叉工具链并生成临时 toolchain 文件）。
func (p *Project) platformToolchainArgs(platform, buildDir string) ([]string, error) {
	if platform == HostPlatform() {
		return nil, nil
	}

	// 自定义工具链文件优先
	for key, path := range p.cfg.Toolchains {
		if normalizePlatformOrEmpty(key) != platform {
			continue
		}
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		full := path
		if !filepath.IsAbs(full) {
			full = filepath.Join(p.projectRoot(), filepath.FromSlash(path))
		}
		if _, err := os.Stat(full); err != nil {
			return nil, fmt.Errorf("toolchain file for %s not found: %s", platform, full)
		}
		return []string{"-DCMAKE_TOOLCHAIN_FILE=" + full}, nil
	}

	if PlatformOS(platform) != PlatformWindows {
		return nil, fmt.Errorf("no built-in toolchain for %s; set toolchains[%q] in .pmconfig/config.json to a CMake toolchain file", platform, platform)
	}

	prefix, ok := mingwToolchainPrefix(platform)
	if !ok {
		return nil, fmt.Errorf("no built-in MinGW-w64 toolchain for %s (supported: windows-amd64, windows-386, windows-arm64)", platform)
	}
	gcc := prefix + "-gcc"
	gpp := prefix + "-g++"
	if _, err := exec.LookPath(gcc); err != nil {
		return nil, fmt.Errorf("cross toolchain not found for %s: %s not found in PATH (install mingw-w64, e.g. 'apt install mingw-w64', or set toolchains[%q] in .pmconfig/config.json)", platform, gcc, platform)
	}
	if _, err := exec.LookPath(gpp); err != nil {
		return nil, fmt.Errorf("cross toolchain not found for %s: %s not found in PATH (install mingw-w64, e.g. 'apt install mingw-w64', or set toolchains[%q] in .pmconfig/config.json)", platform, gpp, platform)
	}

	var sb strings.Builder
	sb.WriteString("set(CMAKE_SYSTEM_NAME Windows)\n")
	sb.WriteString(fmt.Sprintf("set(CMAKE_C_COMPILER %s)\n", gcc))
	sb.WriteString(fmt.Sprintf("set(CMAKE_CXX_COMPILER %s)\n", gpp))
	if _, err := exec.LookPath(prefix + "-windres"); err == nil {
		sb.WriteString(fmt.Sprintf("set(CMAKE_RC_COMPILER %s-windres)\n", prefix))
	}
	sb.WriteString("set(CMAKE_FIND_ROOT_PATH_MODE_PROGRAM NEVER)\n")

	toolchainPath := filepath.Join(buildDir, "toolchain-"+platform+".cmake")
	if err := os.WriteFile(toolchainPath, []byte(sb.String()), 0644); err != nil {
		return nil, fmt.Errorf("failed to write toolchain file: %w", err)
	}
	return []string{"-DCMAKE_TOOLCHAIN_FILE=" + toolchainPath}, nil
}

// mingwToolchainPrefix 返回目标平台对应的 MinGW-w64 工具链前缀。
func mingwToolchainPrefix(platform string) (string, bool) {
	norm := normalizePlatformOrEmpty(platform)
	if norm == "" || PlatformOS(norm) != PlatformWindows {
		return "", false
	}
	parts := strings.Split(norm, "-")
	if len(parts) < 2 {
		return "", false
	}
	switch parts[1] {
	case "amd64":
		return "x86_64-w64-mingw32", true
	case "386":
		return "i686-w64-mingw32", true
	case "arm64":
		return "aarch64-w64-mingw32", true
	}
	return "", false
}

// runBuildScript 执行 .pmconfig/ 下的构建前后脚本（文件不存在则跳过）。
// 脚本按扩展名选择执行器：.sh 用 shell（$SHELL，默认 /bin/bash；Windows 用 bash），
// .bat/.cmd 用 cmd /c，.ps1 用 powershell。Windows 上按 .bat → .cmd → .ps1 → .sh
// 的优先级查找，其它平台只识别 .sh。
// 工作目录为项目根目录，输出写入 out/errW（会出现在构建日志里）。
func (p *Project) runBuildScript(stage, name string, out, errW io.Writer) error {
	scriptPath := p.findBuildScript(name)
	if scriptPath == "" {
		return nil
	}

	fmt.Fprintf(out, "[%s] %s\n", stage, scriptPath)

	exe, args := buildScriptCommand(scriptPath)
	cmd := exec.Command(exe, args...)
	cmd.Dir = p.dirInfo.Root
	cmd.Stdout = out
	cmd.Stderr = errW
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s script failed (%s): %w", stage, scriptPath, err)
	}
	return nil
}

// buildScriptCandidates 返回构建脚本在当前平台上的候选文件名（按优先级）。
// Windows: .bat → .cmd → .ps1 → .sh（Git Bash）；其它平台只识别 .sh。
func buildScriptCandidates(name string) []string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	exts := []string{".sh"}
	if runtime.GOOS == "windows" {
		exts = []string{".bat", ".cmd", ".ps1", ".sh"}
	}
	out := make([]string, 0, len(exts))
	for _, ext := range exts {
		out = append(out, base+ext)
	}
	return out
}

// findBuildScript 在 .pmconfig/ 下按平台优先级查找构建脚本，找不到返回空串。
func (p *Project) findBuildScript(name string) string {
	for _, candidate := range buildScriptCandidates(name) {
		path := filepath.Join(p.configDir(), candidate)
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path
		}
	}
	return ""
}

// buildScriptCommand 根据脚本扩展名返回执行器与参数。
func buildScriptCommand(scriptPath string) (string, []string) {
	switch strings.ToLower(filepath.Ext(scriptPath)) {
	case ".bat", ".cmd":
		return "cmd", []string{"/c", scriptPath}
	case ".ps1":
		return "powershell", []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", scriptPath}
	default: // .sh 及未知扩展名按 shell 脚本处理
		shell := os.Getenv("SHELL")
		if shell == "" {
			if runtime.GOOS == "windows" {
				shell = "bash"
			} else {
				shell = "/bin/bash"
			}
		}
		return shell, []string{scriptPath}
	}
}

// BuildCapture 构建项目并返回合并后的构建日志
func (p *Project) BuildCapture(rebuild bool) (string, error) {
	return p.BuildCaptureForPlatform("", rebuild)
}

// BuildCaptureForPlatform 按目标平台构建并返回合并后的构建日志
func (p *Project) BuildCaptureForPlatform(platform string, rebuild bool) (string, error) {
	var buf bytes.Buffer
	err := p.BuildWithWriterForPlatform(platform, rebuild, &buf, &buf)
	return buf.String(), err
}

// ===================== 运行 =====================

// Run 运行编译后的程序
func (p *Project) Run() error {
	cmd, err := p.RunCommand()
	if err != nil {
		return err
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

// RunCommand 返回运行当前构建模式下可执行文件的命令。
// 标准输入输出保持未设置，调用方可自行接管
// （例如 TUI 通过 tea.ExecProcess 把终端交给子进程）。
// 目标平台与宿主平台不同（交叉编译产物）时返回错误。
func (p *Project) RunCommand() (*exec.Cmd, error) {
	if !p.loaded {
		return nil, fmt.Errorf("project not loaded")
	}

	platform := p.TargetPlatform()
	if platform != HostPlatform() {
		return nil, fmt.Errorf("target platform %s cannot run on host %s; cross-compiled executable must be run on a %s machine", platform, HostPlatform(), platform)
	}

	exePath := p.ResolveExecutableForPlatform(platform)
	if exePath == "" {
		binDir := p.OutputBinDir(platform, p.cfg.BuildMode)
		return nil, fmt.Errorf("executable not found in %s, build the project first", binDir)
	}

	cmd := exec.Command(exePath, strings.Fields(p.cfg.RunArgs)...)
	cmd.Dir = p.dirInfo.Root

	return cmd, nil
}

// ResolveExecutable 定位当前构建模式下的可执行文件（按项目目标平台），找不到返回空串
func (p *Project) ResolveExecutable() string {
	return p.ResolveExecutableForPlatform(p.TargetPlatform())
}

// ResolveExecutableForPlatform 按指定目标平台定位当前构建模式下的可执行文件，
// 找不到返回空串。多平台项目的目录按平台分层，文件后缀按目标平台选择（Windows → .exe）。
func (p *Project) ResolveExecutableForPlatform(platform string) string {
	if strings.TrimSpace(platform) == "" {
		platform = p.TargetPlatform()
	}
	binDir := p.OutputBinDir(platform, p.cfg.BuildMode)
	return p.resolveExecutableIn(binDir, PlatformOS(platform))
}

// resolveExecutableFor 按给定 goos 规则在项目目标平台输出目录中查找可执行文件。
// goos 参数独立出来便于测试 Windows 的 .exe 规则。
func (p *Project) resolveExecutableFor(goos string) string {
	binDir := p.OutputBinDir(p.TargetPlatform(), p.cfg.BuildMode)
	return p.resolveExecutableIn(binDir, goos)
}

// resolveExecutableIn 在 binDir 下按 goos 的可执行文件命名规则查找可执行文件。
func (p *Project) resolveExecutableIn(binDir, goos string) string {
	// 优先按名称（含 debug 的 d 后缀、Windows 的 .exe 后缀）查找
	for _, name := range executableCandidateNames(p.cfg.Name, goos) {
		full := filepath.Join(binDir, name)
		if fi, err := os.Stat(full); err == nil && !fi.IsDir() {
			return full
		}
	}

	// 回退：目录下第一个可执行文件
	entries, err := os.ReadDir(binDir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if isExecutableFileName(e.Name(), fi.Mode(), goos) {
			return filepath.Join(binDir, e.Name())
		}
	}

	return ""
}

// executableCandidateNames 返回构建产物可能的文件名（含 debug 的 d 后缀）。
// Windows 下优先带 .exe 后缀，再回退无后缀；其它平台无后缀。
func executableCandidateNames(name, goos string) []string {
	if goos == "windows" {
		return []string{name + ".exe", name + "d.exe", name, name + "d"}
	}
	return []string{name, name + "d"}
}

// isExecutableFileName 判断目录项是否可作为可执行文件。
// Windows 没有执行权限位，按常见可执行扩展名判断；其它平台按可执行位判断。
func isExecutableFileName(name string, mode os.FileMode, goos string) bool {
	if goos == "windows" {
		switch strings.ToLower(filepath.Ext(name)) {
		case ".exe", ".bat", ".cmd":
			return true
		}
		return false
	}
	return mode&0111 != 0
}

// ===================== 清理 =====================

// Clean 清理当前目标平台的编译产物
func (p *Project) Clean() error {
	return p.CleanForPlatform("")
}

// CleanForPlatform 清理指定目标平台的编译产物（platform 为空时使用项目目标平台）。
// 单平台项目保持原有行为（清空 output/ 与 build/）；声明了 platforms 的项目
// 只清理当前平台的目录（output/<platform>/ 与 build/<platform>/）。
func (p *Project) CleanForPlatform(platform string) error {
	if !p.loaded {
		return fmt.Errorf("project not loaded")
	}

	if p.dirInfo.Root == "" || p.dirInfo.Root == "/" {
		return fmt.Errorf("invalid project root for clean")
	}

	targetPlatform, err := p.resolveBuildPlatform(platform)
	if err != nil {
		return err
	}

	if p.PlatformLayoutEnabled() {
		os.RemoveAll(filepath.Join(p.outputBaseDir(), targetPlatform))
		for _, mode := range []BuildMode{BuildModeDebug, BuildModeRelease} {
			os.MkdirAll(p.OutputBinDir(targetPlatform, mode), 0755)
			os.MkdirAll(p.OutputLibDir(targetPlatform, mode), 0755)
		}
		os.RemoveAll(p.BuildDir(targetPlatform))
		return nil
	}

	os.RemoveAll(p.outputBaseDir())
	for _, mode := range []BuildMode{BuildModeDebug, BuildModeRelease} {
		os.MkdirAll(p.OutputBinDir(targetPlatform, mode), 0755)
		os.MkdirAll(p.OutputLibDir(targetPlatform, mode), 0755)
	}
	os.RemoveAll(p.BuildDir(targetPlatform))

	return nil
}

// ===================== Main 文件扫描 =====================

// ScanMainFiles 扫描 main/ 目录下的可用源文件
func (p *Project) ScanMainFiles() ([]string, error) {
	entries, err := os.ReadDir(p.dirInfo.Main)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var files []string
	goProject := p.BuildSystem() == "go"
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if goProject {
			if ext == ".go" {
				files = append(files, name)
			}
			continue
		}
		if ext == ".cc" || ext == ".cpp" || ext == ".cxx" || ext == ".c" {
			files = append(files, name)
		}
	}

	return files, nil
}

// ===================== 辅助函数 =====================

// runArgv 在 dir 目录下直接执行命令（不经过 shell），输出写入 out/errW。
// 直接传参数组兼容 Windows / Unix，并避免 shell 引号与转义问题。
func runArgv(dir, name string, args []string, out, errW io.Writer) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = out
	cmd.Stderr = errW
	cmd.Stdin = nil
	return cmd.Run()
}

// cmakeGenerator 返回要使用的 CMake 生成器；空串表示使用 CMake 默认生成器。
// 环境变量 PM_CMAKE_GENERATOR 可覆盖；未指定时若本机有 ninja 则优先 Ninja
// （单配置，行为与 Unix 一致）。
func cmakeGenerator() string {
	if g := strings.TrimSpace(os.Getenv("PM_CMAKE_GENERATOR")); g != "" {
		return g
	}
	if _, err := exec.LookPath("ninja"); err == nil {
		return "Ninja"
	}
	return ""
}

// cmakeIsMultiConfig 判断生成器是否为多配置（Visual Studio / Xcode / Ninja Multi-Config）。
// 生成器为空时：Windows 上 CMake 默认使用 Visual Studio（多配置），其它平台默认单配置。
func cmakeIsMultiConfig(generator string) bool {
	if generator == "" {
		return runtime.GOOS == "windows"
	}
	g := strings.ToLower(strings.TrimSpace(generator))
	return strings.HasPrefix(g, "visual studio") ||
		g == "xcode" ||
		strings.Contains(g, "multi-config")
}
