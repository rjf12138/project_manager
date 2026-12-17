package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// SolutionRegistry 记录最近使用过的 .pmsln 解决方案文件（独立于单项目注册表 solution.json）。
// 用于在 pm sln tui 中方便地选择/切换解决方案，不读写单项目的活动项目状态。
type SolutionRegistry struct {
	Solutions []string `json:"solutions"`
	Last      string   `json:"last,omitempty"`
}

// SolutionRegistryPath 返回解决方案注册表文件路径：~/.project_manager/solutions.json
func SolutionRegistryPath() string {
	return filepath.Join(ConfigRoot(), "solutions.json")
}

// LoadSolutionRegistry 读取解决方案注册表；文件不存在或损坏时返回空注册表
func LoadSolutionRegistry() *SolutionRegistry {
	reg := &SolutionRegistry{}
	data, err := os.ReadFile(SolutionRegistryPath())
	if err != nil {
		return reg
	}
	if err := json.Unmarshal(data, reg); err != nil {
		return &SolutionRegistry{}
	}
	return reg
}

// Save 写回解决方案注册表
func (r *SolutionRegistry) Save() error {
	path := SolutionRegistryPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}

// RegisterSolution 记录一个解决方案文件（最近使用排在最前）并设为 last。
// 使用绝对路径，自动去重；文件本身不存在时也允许记录（选择器中会标记 missing）。
func RegisterSolution(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	reg := LoadSolutionRegistry()
	reg.Remove(abs)
	reg.Solutions = append([]string{abs}, reg.Solutions...)
	reg.Last = abs
	return reg.Save()
}

// Remove 从注册表移除指定解决方案路径
func (r *SolutionRegistry) Remove(path string) {
	abs := strings.TrimSpace(path)
	if a, err := filepath.Abs(abs); err == nil {
		abs = a
	}
	solutions := make([]string, 0, len(r.Solutions))
	for _, p := range r.Solutions {
		if p != abs && p != strings.TrimSpace(path) {
			solutions = append(solutions, p)
		}
	}
	r.Solutions = solutions
	if r.Last == abs || r.Last == strings.TrimSpace(path) {
		r.Last = ""
		if len(r.Solutions) > 0 {
			r.Last = r.Solutions[0]
		}
	}
}
