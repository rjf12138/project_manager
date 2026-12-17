package core

import (
	"fmt"
	"runtime"
	"strings"
)

// 平台标识统一为 <os>-<arch>（小写），沿用 Go 的 GOOS/GOARCH 词汇；
// 特殊值 any 表示平台无关（仅用于包内容）。
const (
	PlatformAny     = "any"
	PlatformLinux   = "linux"
	PlatformWindows = "windows"
	PlatformDarwin  = "darwin"
)

var validPlatformOS = map[string]bool{
	"linux":   true,
	"windows": true,
	"darwin":  true,
	"android": true,
	"ios":     true,
	"freebsd": true,
}

var platformOSAliases = map[string]string{
	"win":   "windows",
	"win32": "windows",
	"macos": "darwin",
	"osx":   "darwin",
	"mac":   "darwin",
}

var validPlatformArch = map[string]bool{
	"amd64":   true,
	"arm64":   true,
	"arm":     true,
	"386":     true,
	"riscv64": true,
	"loong64": true,
}

var platformArchAliases = map[string]string{
	"x86_64":  "amd64",
	"x64":     "amd64",
	"win64":   "amd64",
	"aarch64": "arm64",
	"armv8":   "arm64",
	"armv7":   "arm",
	"armhf":   "arm",
	"i686":    "386",
	"i386":    "386",
	"win32":   "386",
}

// HostPlatform 返回宿主平台标识（如 linux-amd64）。
func HostPlatform() string {
	return runtime.GOOS + "-" + runtime.GOARCH
}

// NormalizePlatform 把平台标识归一化为 <os>-<arch>（可带第三段 ABI 后缀）。
// 支持常见别名（如 windows-x64 → windows-amd64、linux-aarch64 → linux-arm64）；
// 特殊值 any 原样返回。
func NormalizePlatform(input string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(input))
	if s == "" {
		return "", fmt.Errorf("platform is empty")
	}
	if s == PlatformAny {
		return PlatformAny, nil
	}
	parts := strings.Split(s, "-")
	if len(parts) < 2 || len(parts) > 3 {
		return "", fmt.Errorf("invalid platform %q (expected <os>-<arch>, e.g. linux-amd64)", input)
	}
	osName := normalizePlatformOS(parts[0])
	arch := normalizePlatformArch(parts[1])
	if osName == "" || arch == "" {
		return "", fmt.Errorf("unsupported platform %q (supported: linux/windows/darwin/android/ios/freebsd with amd64/arm64/arm/386/riscv64/loong64)", input)
	}
	if len(parts) == 3 {
		if strings.TrimSpace(parts[2]) == "" {
			return "", fmt.Errorf("invalid platform %q", input)
		}
		return osName + "-" + arch + "-" + strings.ToLower(parts[2]), nil
	}
	return osName + "-" + arch, nil
}

func normalizePlatformOS(token string) string {
	token = strings.ToLower(strings.TrimSpace(token))
	if alias, ok := platformOSAliases[token]; ok {
		return alias
	}
	if validPlatformOS[token] {
		return token
	}
	return ""
}

func normalizePlatformArch(token string) string {
	token = strings.ToLower(strings.TrimSpace(token))
	if alias, ok := platformArchAliases[token]; ok {
		return alias
	}
	if validPlatformArch[token] {
		return token
	}
	return ""
}

// normalizePlatformOrEmpty 归一化平台标识；空串或非法输入返回空串。
func normalizePlatformOrEmpty(input string) string {
	norm, err := NormalizePlatform(input)
	if err != nil {
		return ""
	}
	return norm
}

// PlatformOS 返回平台标识中的 OS 部分（如 windows-amd64 → windows）。
func PlatformOS(platform string) string {
	if norm := normalizePlatformOrEmpty(platform); norm != "" {
		platform = norm
	}
	if i := strings.Index(platform, "-"); i > 0 {
		return strings.ToLower(platform[:i])
	}
	return strings.ToLower(strings.TrimSpace(platform))
}

// PlatformArch 返回平台标识中的架构部分（如 windows-amd64 → amd64）。
func PlatformArch(platform string) string {
	if norm := normalizePlatformOrEmpty(platform); norm != "" {
		platform = norm
	}
	parts := strings.Split(platform, "-")
	if len(parts) >= 2 {
		return strings.ToLower(parts[1])
	}
	return ""
}
