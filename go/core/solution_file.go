package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SolutionSchemaVersion 当前 .pmsln 文件格式版本
const SolutionSchemaVersion = 1

// SolutionFile 表示可随仓库共享的解决方案文件（.pmsln，自有格式）。
// 与全局注册表 Solution（~/.project_manager/solution.json）不同：
// .pmsln 管理成员项目、解决方案配置、启动项目与项目间依赖，路径相对文件所在目录。
type SolutionFile struct {
	Path string `json:"-"`

	Schema         int                       `json:"schema"`
	Name           string                    `json:"name"`
	Projects       []SolutionMember          `json:"projects"`
	StartupProject string                    `json:"startup_project,omitempty"`
	Configurations map[string]SolutionConfig `json:"configurations,omitempty"`
	Dependencies   map[string][]string       `json:"dependencies,omitempty"`
}

// SolutionMember 解决方案成员
type SolutionMember struct {
	Name string `json:"name,omitempty"`
	Path string `json:"path"`
}

// SolutionConfig 解决方案配置（目前只映射 build_mode）
type SolutionConfig struct {
	BuildMode BuildMode `json:"build_mode"`
}

// LoadSolutionFile 读取 .pmsln 文件（不修改磁盘）
func LoadSolutionFile(path string) (*SolutionFile, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("failed to read solution file: %w", err)
	}
	var s SolutionFile
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("failed to parse solution file %s: %w", abs, err)
	}
	s.Path = abs
	return &s, nil
}

// Save 写回 .pmsln 文件（UTF-8、2 空格缩进，便于 diff）
func (s *SolutionFile) Save() error {
	if strings.TrimSpace(s.Path) == "" {
		return fmt.Errorf("solution file path is empty")
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0755); err != nil {
		return err
	}
	return os.WriteFile(s.Path, append(data, '\n'), 0644)
}

// absMemberPath 返回成员项目的绝对路径（Path 相对 .pmsln 所在目录解析，也支持绝对路径）
func (s *SolutionFile) absMemberPath(m SolutionMember) string {
	p := filepath.FromSlash(strings.TrimSpace(m.Path))
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(filepath.Dir(s.Path), p))
}

// MemberName 返回成员在解决方案内的名称（缺省取项目配置 name，再退回目录名）
func (s *SolutionFile) MemberName(m SolutionMember) string {
	if n := strings.TrimSpace(m.Name); n != "" {
		return n
	}
	abs := s.absMemberPath(m)
	if data, _, err := readConfigData(abs); err == nil {
		var cfg ProjectConfig
		if json.Unmarshal(data, &cfg) == nil && strings.TrimSpace(cfg.Name) != "" {
			return strings.TrimSpace(cfg.Name)
		}
	}
	return filepath.Base(abs)
}

// ProjectNames 返回成员名列表（声明顺序）
func (s *SolutionFile) ProjectNames() []string {
	out := make([]string, 0, len(s.Projects))
	for _, m := range s.Projects {
		out = append(out, s.MemberName(m))
	}
	return out
}

// Startup 返回启动项目名（未设置时为第一个成员）
func (s *SolutionFile) Startup() string {
	if strings.TrimSpace(s.StartupProject) != "" {
		return strings.TrimSpace(s.StartupProject)
	}
	if len(s.Projects) > 0 {
		return s.MemberName(s.Projects[0])
	}
	return ""
}

// ResolvePath 按成员名返回项目绝对路径
func (s *SolutionFile) ResolvePath(memberName string) (string, error) {
	for _, m := range s.Projects {
		if s.MemberName(m) == memberName {
			return s.absMemberPath(m), nil
		}
	}
	return "", fmt.Errorf("project %q is not a member of solution %s", memberName, s.Name)
}

// Validate 校验解决方案文件内容：成员唯一、路径存在且为 pm 项目、
// 启动项目与依赖引用合法、无依赖环。
func (s *SolutionFile) Validate() error {
	if s.Schema != SolutionSchemaVersion {
		return fmt.Errorf("unsupported solution schema %d (expected %d)", s.Schema, SolutionSchemaVersion)
	}
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("solution name is required")
	}
	if len(s.Projects) == 0 {
		return fmt.Errorf("solution has no projects")
	}

	seen := make(map[string]bool, len(s.Projects))
	for _, m := range s.Projects {
		name := s.MemberName(m)
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("solution member has empty name (path: %s)", m.Path)
		}
		if seen[name] {
			return fmt.Errorf("duplicate solution member %q", name)
		}
		seen[name] = true

		if strings.TrimSpace(m.Path) == "" {
			return fmt.Errorf("project %q has empty path", name)
		}
		abs := s.absMemberPath(m)
		fi, err := os.Stat(abs)
		if err != nil || !fi.IsDir() {
			return fmt.Errorf("project %q path does not exist: %s", name, abs)
		}
		if !projectPathValid(abs) {
			return fmt.Errorf("project %q is not a pm project (no .pmconfig/config.json or go.mod): %s", name, abs)
		}
	}

	if sp := strings.TrimSpace(s.StartupProject); sp != "" && !seen[sp] {
		return fmt.Errorf("startup_project %q is not a solution member", sp)
	}
	for cfgName, cfg := range s.Configurations {
		if strings.TrimSpace(cfgName) == "" {
			return fmt.Errorf("configuration name is empty")
		}
		if cfg.BuildMode != BuildModeDebug && cfg.BuildMode != BuildModeRelease {
			return fmt.Errorf("configuration %q has invalid build_mode %q (expected debug or release)", cfgName, cfg.BuildMode)
		}
	}
	if _, err := s.BuildOrder(); err != nil {
		return err
	}
	return nil
}

func projectPathValid(abs string) bool {
	if _, _, err := readConfigData(abs); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(abs, "go.mod")); err == nil {
		return true
	}
	return false
}

// normalizedDependencies 校验并返回依赖表（成员名 → 依赖成员名列表）
func (s *SolutionFile) normalizedDependencies(members map[string]bool) (map[string][]string, error) {
	out := make(map[string][]string, len(s.Dependencies))
	for rawKey, rawDeps := range s.Dependencies {
		key := strings.TrimSpace(rawKey)
		if !members[key] {
			return nil, fmt.Errorf("dependencies references unknown project %q", key)
		}
		seenDep := make(map[string]bool, len(rawDeps))
		deps := make([]string, 0, len(rawDeps))
		for _, d := range rawDeps {
			d = strings.TrimSpace(d)
			if d == "" || seenDep[d] {
				continue
			}
			if !members[d] {
				return nil, fmt.Errorf("project %q depends on unknown project %q", key, d)
			}
			seenDep[d] = true
			deps = append(deps, d)
		}
		if len(deps) > 0 {
			out[key] = deps
		}
	}
	return out, nil
}

// BuildOrder 返回按依赖拓扑排序的成员列表（同级按 projects 声明顺序）；有环时报错。
func (s *SolutionFile) BuildOrder() ([]string, error) {
	names := s.ProjectNames()
	members := make(map[string]bool, len(names))
	for _, n := range names {
		members[n] = true
	}
	deps, err := s.normalizedDependencies(members)
	if err != nil {
		return nil, err
	}

	placed := make(map[string]bool, len(names))
	order := make([]string, 0, len(names))
	for len(order) < len(names) {
		progressed := false
		for _, name := range names {
			if placed[name] {
				continue
			}
			ready := true
			for _, dep := range deps[name] {
				if !placed[dep] {
					ready = false
					break
				}
			}
			if ready {
				placed[name] = true
				order = append(order, name)
				progressed = true
			}
		}
		if !progressed {
			var cyclic []string
			for _, name := range names {
				if !placed[name] {
					cyclic = append(cyclic, name)
				}
			}
			sort.Strings(cyclic)
			return nil, fmt.Errorf("dependency cycle detected in solution (involving: %s)", strings.Join(cyclic, ", "))
		}
	}
	return order, nil
}

// BuildOrderFor 返回构建指定成员所需的最小子集（该成员及其传递依赖），按拓扑序
func (s *SolutionFile) BuildOrderFor(project string) ([]string, error) {
	names := s.ProjectNames()
	members := make(map[string]bool, len(names))
	for _, n := range names {
		members[n] = true
	}
	if !members[project] {
		return nil, fmt.Errorf("project %q is not a solution member", project)
	}
	deps, err := s.normalizedDependencies(members)
	if err != nil {
		return nil, err
	}

	need := make(map[string]bool)
	var add func(string)
	add = func(p string) {
		if need[p] {
			return
		}
		need[p] = true
		for _, d := range deps[p] {
			add(d)
		}
	}
	add(project)

	order, err := s.BuildOrder()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(order))
	for _, n := range order {
		if need[n] {
			out = append(out, n)
		}
	}
	return out, nil
}

// BuildModeFor 返回解决方案配置映射到的构建模式；未定义时返回空串（不覆盖项目自身模式）。
// configurations 为空的手写文件按 debug/release 兜底。
func (s *SolutionFile) BuildModeFor(project, config string) BuildMode {
	config = strings.TrimSpace(config)
	if len(s.Configurations) > 0 {
		return s.Configurations[config].BuildMode
	}
	switch strings.ToLower(config) {
	case "debug":
		return BuildModeDebug
	case "release":
		return BuildModeRelease
	}
	return ""
}

// DiscoverSolutionFile 从 startDir 向上查找 .pmsln 文件。
// 找到唯一文件返回其绝对路径；同目录多个文件时报错；找不到返回空串。
func DiscoverSolutionFile(startDir string) (string, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", err
	}
	for {
		matches, err := filepath.Glob(filepath.Join(dir, "*.pmsln"))
		if err != nil {
			return "", err
		}
		if len(matches) == 1 {
			return matches[0], nil
		}
		if len(matches) > 1 {
			sort.Strings(matches)
			return "", fmt.Errorf("multiple .pmsln files found in %s: %s (use -f to choose one)", dir, strings.Join(matches, ", "))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// AddMember 把项目（绝对路径）加入解决方案并写回文件
func (s *SolutionFile) AddMember(name, projectPath string, startup bool) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("member name is required")
	}
	abs, err := filepath.Abs(projectPath)
	if err != nil {
		return err
	}
	for _, m := range s.Projects {
		if s.MemberName(m) == name {
			return fmt.Errorf("solution already contains project %q", name)
		}
	}
	rel, err := filepath.Rel(filepath.Dir(s.Path), abs)
	if err != nil {
		rel = abs
	}
	s.Projects = append(s.Projects, SolutionMember{Name: name, Path: filepath.ToSlash(rel)})
	if startup {
		s.StartupProject = name
	}
	return s.Save()
}

// RemoveMember 移除成员及引用它的依赖声明，并写回文件
func (s *SolutionFile) RemoveMember(name string) error {
	idx := -1
	for i, m := range s.Projects {
		if s.MemberName(m) == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("project %q is not a solution member", name)
	}
	s.Projects = append(s.Projects[:idx], s.Projects[idx+1:]...)

	delete(s.Dependencies, name)
	for k, deps := range s.Dependencies {
		filtered := make([]string, 0, len(deps))
		for _, d := range deps {
			if strings.TrimSpace(d) != name {
				filtered = append(filtered, d)
			}
		}
		if len(filtered) == 0 {
			delete(s.Dependencies, k)
		} else {
			s.Dependencies[k] = filtered
		}
	}
	if s.StartupProject == name {
		s.StartupProject = ""
	}
	return s.Save()
}
