package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizePlatform(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"linux-amd64", "linux-amd64", true},
		{"Linux-X86_64", "linux-amd64", true},
		{"windows-x64", "windows-amd64", true},
		{"windows-win64", "windows-amd64", true},
		{"win-amd64", "windows-amd64", true},
		{"windows-i686", "windows-386", true},
		{"linux-aarch64", "linux-arm64", true},
		{"linux-armv7", "linux-arm", true},
		{"linux-armhf", "linux-arm", true},
		{"macos-arm64", "darwin-arm64", true},
		{"osx-x86_64", "darwin-amd64", true},
		{"linux-amd64-musl", "linux-amd64-musl", true},
		{"any", "any", true},
		{"", "", false},
		{"linux", "", false},
		{"linux-sparc", "", false},
		{"ubuntu-amd64", "", false},
		{"linux-amd64-", "", false},
	}
	for _, tc := range cases {
		got, err := NormalizePlatform(tc.in)
		if tc.ok {
			if err != nil || got != tc.want {
				t.Errorf("NormalizePlatform(%q) = %q, %v; want %q, nil", tc.in, got, err, tc.want)
			}
			continue
		}
		if err == nil {
			t.Errorf("NormalizePlatform(%q) = %q, want error", tc.in, got)
		}
	}
}

func TestPlatformOS(t *testing.T) {
	cases := map[string]string{
		"windows-amd64": "windows",
		"Linux-AArch64": "linux",
		"darwin-arm64":  "darwin",
		"linux":         "linux",
	}
	for in, want := range cases {
		if got := PlatformOS(in); got != want {
			t.Errorf("PlatformOS(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProjectPlatformPaths(t *testing.T) {
	tmp := t.TempDir()
	full, err := CreateProject("Paths", tmp)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}

	// 默认（未声明 platforms）：沿用单平台布局
	if proj.PlatformLayoutEnabled() {
		t.Fatal("default project should not enable platform layout")
	}
	if got, want := proj.LibDir("", BuildModeDebug), filepath.Join(full, "lib", "debug"); got != want {
		t.Errorf("LibDir = %q, want %q", got, want)
	}
	if got, want := proj.OutputBinDir("", BuildModeDebug), filepath.Join(full, "output", "debug", "bin"); got != want {
		t.Errorf("OutputBinDir = %q, want %q", got, want)
	}
	if got, want := proj.BuildDir(""), filepath.Join(full, "build"); got != want {
		t.Errorf("BuildDir = %q, want %q", got, want)
	}

	cfg := proj.Config()
	cfg.Platforms = []string{"Linux-X86_64", "windows-x64"}
	cfg.TargetPlatform = "Windows-X64"
	if err := proj.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	if !proj.PlatformLayoutEnabled() {
		t.Fatal("platform layout should be enabled after configuring platforms")
	}
	if got := proj.TargetPlatform(); got != "windows-amd64" {
		t.Errorf("TargetPlatform = %q, want windows-amd64", got)
	}
	if got := proj.SupportedPlatforms(); len(got) != 2 || got[0] != "linux-amd64" || got[1] != "windows-amd64" {
		t.Errorf("SupportedPlatforms = %v", got)
	}
	if got, want := proj.LibDir("windows-amd64", BuildModeDebug), filepath.Join(full, "lib", "windows-amd64", "debug"); got != want {
		t.Errorf("LibDir = %q, want %q", got, want)
	}
	if got, want := proj.OutputBinDir("windows-amd64", BuildModeRelease), filepath.Join(full, "output", "windows-amd64", "release", "bin"); got != want {
		t.Errorf("OutputBinDir = %q, want %q", got, want)
	}
	if got, want := proj.OutputLibDir("linux-amd64", BuildModeDebug), filepath.Join(full, "output", "linux-amd64", "debug", "lib"); got != want {
		t.Errorf("OutputLibDir = %q, want %q", got, want)
	}
	if got, want := proj.BuildDir("windows-amd64"), filepath.Join(full, "build", "windows-amd64"); got != want {
		t.Errorf("BuildDir = %q, want %q", got, want)
	}

	target := proj.PackageTarget()
	if target.Platform != "windows-amd64" {
		t.Errorf("PackageTarget.Platform = %q", target.Platform)
	}
	if target.LibDebug != filepath.Join(full, "lib", "windows-amd64", "debug") {
		t.Errorf("PackageTarget.LibDebug = %q", target.LibDebug)
	}
	if target.LibRelease != filepath.Join(full, "lib", "windows-amd64", "release") {
		t.Errorf("PackageTarget.LibRelease = %q", target.LibRelease)
	}
}

func TestEffectiveBuildPlatformValidation(t *testing.T) {
	tmp := t.TempDir()
	full, err := CreateProject("Val", tmp)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}

	cross := "windows-amd64"
	if HostPlatform() == cross {
		cross = "linux-amd64"
	}

	// 未声明 platforms：默认宿主平台；显式目标平台允许（目录保持单平台布局）
	if got, err := proj.EffectiveBuildPlatform(""); err != nil || got != HostPlatform() {
		t.Errorf("EffectiveBuildPlatform(\"\") = %q, %v; want %q", got, err, HostPlatform())
	}
	if got, err := proj.EffectiveBuildPlatform(cross); err != nil || got != cross {
		t.Errorf("cross target without platforms = %q, %v; want %q", got, err, cross)
	}

	cfg := proj.Config()
	cfg.Platforms = []string{"linux-amd64", "windows-amd64"}
	cfg.TargetPlatform = "windows-amd64"
	if err := proj.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	if got, err := proj.EffectiveBuildPlatform(""); err != nil || got != "windows-amd64" {
		t.Errorf("default target platform = %q, %v; want windows-amd64", got, err)
	}
	if got, err := proj.EffectiveBuildPlatform("windows-x64"); err != nil || got != "windows-amd64" {
		t.Errorf("alias platform = %q, %v; want windows-amd64", got, err)
	}
	if _, err := proj.EffectiveBuildPlatform("linux-arm64"); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Errorf("undeclared platform should error, got %v", err)
	}
}

func TestGenerateCMakePlatformLayout(t *testing.T) {
	tmp := t.TempDir()
	full, err := CreateProject("Plat", tmp)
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

	out := GenerateCMakeLists(cfg, proj.DirInfo())
	for _, want := range []string{
		`set(PM_TARGET_PLATFORM "windows-amd64"`,
		`output/${PM_TARGET_PLATFORM}/release/bin`,
		`output/${PM_TARGET_PLATFORM}/release/lib`,
		`lib/${PM_TARGET_PLATFORM}/release`,
		`CMAKE_RUNTIME_OUTPUT_DIRECTORY_DEBUG ${CMAKE_SOURCE_DIR}/output/${PM_TARGET_PLATFORM}/debug/bin`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("multi-platform CMakeLists missing %q:\n%s", want, out)
		}
	}

	outLinux := GenerateCMakeListsForPlatform(cfg, proj.DirInfo(), "linux-amd64")
	if !strings.Contains(outLinux, `set(PM_TARGET_PLATFORM "linux-amd64"`) {
		t.Errorf("platform override not reflected:\n%s", outLinux)
	}

	// 单平台项目保持原样，不引入 PM_TARGET_PLATFORM
	plainCfg := proj.Config()
	plainCfg.Platforms = nil
	plainCfg.TargetPlatform = ""
	plain := GenerateCMakeLists(plainCfg, proj.DirInfo())
	if strings.Contains(plain, "PM_TARGET_PLATFORM") {
		t.Errorf("single-platform CMakeLists should not contain PM_TARGET_PLATFORM:\n%s", plain)
	}
	if !strings.Contains(plain, "output/release/bin") {
		t.Errorf("single-platform output dir missing:\n%s", plain)
	}
}

func TestResolveExecutableForTargetPlatform(t *testing.T) {
	tmp := t.TempDir()
	full, err := CreateProject("PlatExe", tmp)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}

	cfg := proj.Config()
	cfg.Platforms = []string{"linux-amd64", "windows-amd64"}
	cfg.TargetPlatform = "windows-amd64"
	cfg.BuildMode = BuildModeRelease
	if err := proj.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	winExe := filepath.Join(full, "output", "windows-amd64", "release", "bin", "PlatExe.exe")
	linuxExe := filepath.Join(full, "output", "linux-amd64", "release", "bin", "PlatExe")
	for _, p := range []string{winExe, linuxExe} {
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if got := proj.ResolveExecutable(); got != winExe {
		t.Errorf("ResolveExecutable = %q, want %q", got, winExe)
	}
	if got := proj.ResolveExecutableForPlatform("linux-amd64"); got != linuxExe {
		t.Errorf("ResolveExecutableForPlatform(linux-amd64) = %q, want %q", got, linuxExe)
	}
}

func TestRunCommandRejectsCrossTarget(t *testing.T) {
	tmp := t.TempDir()
	full, err := CreateProject("CrossRun", tmp)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}

	cross := "windows-amd64"
	if HostPlatform() == cross {
		cross = "linux-amd64"
	}
	cfg := proj.Config()
	cfg.Platforms = []string{cross}
	cfg.TargetPlatform = cross
	if err := proj.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := proj.RunCommand(); err == nil || !strings.Contains(err.Error(), "cannot run on host") {
		t.Errorf("RunCommand on cross target error = %v, want cannot-run error", err)
	}
}

func TestPlatformToolchainArgs(t *testing.T) {
	tmp := t.TempDir()
	full, err := CreateProject("TC", tmp)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := LoadProject(full)
	if err != nil {
		t.Fatal(err)
	}
	buildDir := t.TempDir()

	// 宿主平台：不需要工具链
	if args, err := proj.platformToolchainArgs(HostPlatform(), buildDir); err != nil || len(args) != 0 {
		t.Errorf("host platform toolchain args = %v, %v; want none", args, err)
	}

	// 自定义工具链（相对项目根解析）
	rel := filepath.Join("cmake", "mingw.cmake")
	fullTC := filepath.Join(full, rel)
	if err := os.MkdirAll(filepath.Dir(fullTC), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullTC, []byte("# custom toolchain\n"), 0644); err != nil {
		t.Fatal(err)
	}
	proj.cfg.Toolchains = map[string]string{"windows-amd64": rel}
	args, err := proj.platformToolchainArgs("windows-amd64", buildDir)
	if err != nil || len(args) != 1 || !strings.HasPrefix(args[0], "-DCMAKE_TOOLCHAIN_FILE=") || !strings.HasSuffix(args[0], fullTC) {
		t.Errorf("custom toolchain args = %v, %v; want -DCMAKE_TOOLCHAIN_FILE=%s", args, err, fullTC)
	}

	// 自定义工具链文件不存在
	proj.cfg.Toolchains = map[string]string{"windows-amd64": "cmake/missing.cmake"}
	if _, err := proj.platformToolchainArgs("windows-amd64", buildDir); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing custom toolchain error = %v", err)
	}

	// 非 Windows 交叉平台且无自定义工具链
	proj.cfg.Toolchains = nil
	if _, err := proj.platformToolchainArgs("linux-arm64", buildDir); err == nil || !strings.Contains(err.Error(), "no built-in toolchain") {
		t.Errorf("non-windows cross error = %v", err)
	}

	// 内置 MinGW 探测：用假工具链验证生成的 toolchain 文件内容
	binDir := t.TempDir()
	for _, name := range []string{"x86_64-w64-mingw32-gcc", "x86_64-w64-mingw32-g++", "x86_64-w64-mingw32-windres"} {
		p := filepath.Join(binDir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir)
	args, err = proj.platformToolchainArgs("windows-amd64", buildDir)
	if err != nil || len(args) != 1 {
		t.Fatalf("mingw toolchain args = %v, %v", args, err)
	}
	tcPath := strings.TrimPrefix(args[0], "-DCMAKE_TOOLCHAIN_FILE=")
	data, err := os.ReadFile(tcPath)
	if err != nil {
		t.Fatalf("read toolchain file: %v", err)
	}
	for _, want := range []string{
		"set(CMAKE_SYSTEM_NAME Windows)",
		"set(CMAKE_C_COMPILER x86_64-w64-mingw32-gcc)",
		"set(CMAKE_CXX_COMPILER x86_64-w64-mingw32-g++)",
		"set(CMAKE_RC_COMPILER x86_64-w64-mingw32-windres)",
		"set(CMAKE_FIND_ROOT_PATH_MODE_PROGRAM NEVER)",
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("toolchain file missing %q:\n%s", want, data)
		}
	}

	// PATH 中没有工具链时的报错
	t.Setenv("PATH", t.TempDir())
	if _, err := proj.platformToolchainArgs("windows-amd64", buildDir); err == nil || !strings.Contains(err.Error(), "cross toolchain not found") {
		t.Errorf("missing mingw error = %v", err)
	}
}

// 真实交叉编译：需要 cmake 与 MinGW-w64（缺失则跳过）。
func TestCrossCompileWindowsExecutable(t *testing.T) {
	if _, err := exec.LookPath("cmake"); err != nil {
		t.Skip("cmake not installed")
	}
	if _, err := exec.LookPath("x86_64-w64-mingw32-g++"); err != nil {
		t.Skip("mingw-w64 not installed")
	}

	tmp := t.TempDir()
	full, err := CreateProject("CrossWin", tmp)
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
	want := filepath.Join(full, "output", "windows-amd64", "release", "bin", "CrossWin.exe")
	if exe != want {
		t.Fatalf("resolved exe = %q, want %q\n%s", exe, want, log)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("read exe: %v", err)
	}
	if len(data) < 2 || string(data[:2]) != "MZ" {
		preview := data
		if len(preview) > 2 {
			preview = preview[:2]
		}
		t.Errorf("produced file is not a PE executable (first bytes %q)", preview)
	}

	// 清理只影响目标平台
	linuxMarker := filepath.Join(full, "output", "linux-amd64", "release", "bin", "keep.bin")
	if err := os.MkdirAll(filepath.Dir(linuxMarker), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(linuxMarker, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := proj.CleanForPlatform("windows-amd64"); err != nil {
		t.Fatalf("CleanForPlatform: %v", err)
	}
	if _, err := os.Stat(exe); !os.IsNotExist(err) {
		t.Errorf("windows output should be removed by clean, stat err = %v", err)
	}
	if _, err := os.Stat(linuxMarker); err != nil {
		t.Errorf("other platform output should be kept: %v", err)
	}
}
