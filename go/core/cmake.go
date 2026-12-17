package core

import (
	"fmt"
	"path/filepath"
	"strings"
)

// cmakePath 把配置里的目录转成 CMake 可用的路径：
// 相对路径按项目根解析，绝对路径原样使用。
func cmakePath(dir string) string {
	if filepath.IsAbs(dir) {
		return filepath.ToSlash(dir)
	}
	return "${CMAKE_SOURCE_DIR}/" + filepath.ToSlash(dir)
}

// targetTypeFromGenerateType 把 generate_type 映射为 targets[].type；无效值返回 false。
func targetTypeFromGenerateType(gt GenerateType) (string, bool) {
	switch gt {
	case GenerateTypeExecutable:
		return "executable", true
	case GenerateTypeStaticLib:
		return "static_lib", true
	case GenerateTypeSharedLib:
		return "share_lib", true
	}
	return "", false
}

// effectiveTargets 返回实际参与 CMake 生成的目标列表：
//   - targets 有多个目标：属于多目标配置，原样使用（generate_type 不适用）；
//   - targets 只有一个目标：用 generate_type 覆盖其类型（TUI 只暴露 generate_type）；
//   - targets 为空：按 generate_type 生成一个默认目标（缺省为可执行文件）。
func effectiveTargets(cfg ProjectConfig) []Target {
	if len(cfg.Targets) > 1 {
		return cfg.Targets
	}

	typ, ok := targetTypeFromGenerateType(cfg.GenerateType)
	if len(cfg.Targets) == 1 {
		target := cfg.Targets[0]
		if ok {
			target.Type = typ
		}
		return []Target{target}
	}

	if !ok {
		typ = "executable"
	}
	return []Target{{Name: cfg.Name, Type: typ}}
}

// configTargetPlatform 返回配置里的目标平台（规范化）；未设置/非法时为宿主平台。
func configTargetPlatform(cfg ProjectConfig) string {
	if norm := normalizePlatformOrEmpty(cfg.TargetPlatform); norm != "" {
		return norm
	}
	return HostPlatform()
}

// GenerateCMakeLists 根据项目配置生成 CMakeLists.txt 内容
func GenerateCMakeLists(cfg ProjectConfig, dirInfo ProjectDirInfo) string {
	return GenerateCMakeListsForPlatform(cfg, dirInfo, "")
}

// GenerateCMakeListsForPlatform 按指定目标平台生成 CMakeLists.txt 内容。
// platform 为空时使用配置里的 target_platform（缺省宿主平台）。
// 声明了 cfg.Platforms 的项目生成按平台分层的目录，并通过 CMake 变量
// PM_TARGET_PLATFORM（构建时由 pm build --platform 传入）选择平台。
func GenerateCMakeListsForPlatform(cfg ProjectConfig, dirInfo ProjectDirInfo, platform string) string {
	var sb strings.Builder

	buildMode := string(cfg.BuildMode)
	layered := len(cfg.Platforms) > 0
	if norm := normalizePlatformOrEmpty(platform); norm != "" {
		platform = norm
	} else {
		platform = configTargetPlatform(cfg)
	}

	// 基本信息
	sb.WriteString(fmt.Sprintf("cmake_minimum_required(VERSION %s)\n\n", cfg.CMakeMinimum))
	sb.WriteString(fmt.Sprintf("project(%s VERSION %s LANGUAGES %s)\n\n", cfg.Name, cfg.Version, cfg.Language))

	// 多平台项目：目标平台变量（构建时 -DPM_TARGET_PLATFORM=<os>-<arch> 覆盖）
	if layered {
		sb.WriteString(fmt.Sprintf("set(PM_TARGET_PLATFORM %q CACHE STRING \"Target platform (<os>-<arch>)\")\n\n", platform))
	}

	// C++ 标准
	if cfg.Language == "CXX" && cfg.CXXStandard > 0 {
		sb.WriteString(fmt.Sprintf("set(CMAKE_CXX_STANDARD %d)\n", cfg.CXXStandard))
		sb.WriteString("set(CMAKE_CXX_STANDARD_REQUIRED ON)\n\n")
	}

	// Debug 后缀
	sb.WriteString("set(CMAKE_DEBUG_POSTFIX d)\n\n")

	// 编译器标志（按当前构建模式应用 build_options）
	// GNU/Clang 与 MSVC 各生成一套；-march=native 默认关闭（需要时用
	// build_options.<mode>.extra_flags 显式开启），-rdynamic 只作用于可执行目标
	// （见下方 CMAKE_EXE_LINKER_FLAGS）。
	modeOpts := cfg.BuildOptions.Debug
	if cfg.BuildMode == BuildModeRelease {
		modeOpts = cfg.BuildOptions.Release
	}

	var gnuFlags []string
	if cfg.BuildMode == BuildModeDebug {
		gnuFlags = appendUnique(gnuFlags, "-g", "-ggdb")
	} else {
		gnuFlags = appendUnique(gnuFlags, "-O3")
	}
	gnuFlags = appendUnique(gnuFlags,
		"-DCHECK_PTHREAD_RETURN_VALUE",
		"-D_FILE_OFFSET_BITS=64",
	)
	if opt := strings.TrimSpace(modeOpts.Optimization); opt != "" {
		gnuFlags = appendUnique(gnuFlags, opt)
	}
	for _, f := range modeOpts.ExtraFlags {
		if f = strings.TrimSpace(f); f != "" {
			gnuFlags = appendUnique(gnuFlags, f)
		}
	}
	for _, d := range modeOpts.Defines {
		if d = strings.TrimSpace(d); d != "" {
			gnuFlags = appendUnique(gnuFlags, "-D"+d)
		}
	}

	var msvcFlags []string
	msvcFlags = appendUnique(msvcFlags, "/EHsc", "/W3")
	for _, d := range modeOpts.Defines {
		if d = strings.TrimSpace(d); d != "" {
			msvcFlags = appendUnique(msvcFlags, "/D"+d)
		}
	}

	sb.WriteString("# Compiler flags\n")
	sb.WriteString("if(MSVC)\n")
	sb.WriteString("    set(PM_CXX_FLAGS\n")
	for _, f := range msvcFlags {
		sb.WriteString("        " + f + "\n")
	}
	sb.WriteString("    )\n")
	sb.WriteString("else()\n")
	sb.WriteString("    set(PM_CXX_FLAGS\n")
	for _, f := range gnuFlags {
		sb.WriteString("        " + f + "\n")
	}
	sb.WriteString("    )\n")
	sb.WriteString("endif()\n")
	sb.WriteString("string(REPLACE \";\" \" \" PM_CXX_FLAGS \"${PM_CXX_FLAGS}\")\n")
	sb.WriteString("set(CMAKE_CXX_FLAGS \"${CMAKE_CXX_FLAGS} ${PM_CXX_FLAGS}\")\n\n")

	// 输出目录：单配置生成器按当前 build_mode，多配置生成器（VS/Xcode）按 _DEBUG/_RELEASE；
	// 多平台项目在 output 与模式之间插入 ${PM_TARGET_PLATFORM} 层。
	outDir := strings.TrimSpace(cfg.OutputDir)
	if outDir == "" {
		outDir = "output"
	}
	platformPart := ""
	if layered {
		platformPart = "/${PM_TARGET_PLATFORM}"
	}
	sb.WriteString("# Output directories\n")
	sb.WriteString(fmt.Sprintf(
		"set(EXECUTABLE_OUTPUT_PATH ${CMAKE_SOURCE_DIR}/%s%s/%s/bin)\n",
		outDir, platformPart, buildMode))
	sb.WriteString(fmt.Sprintf(
		"set(LIBRARY_OUTPUT_PATH ${CMAKE_SOURCE_DIR}/%s%s/%s/lib)\n",
		outDir, platformPart, buildMode))
	for _, mode := range []string{"DEBUG", "RELEASE"} {
		dir := strings.ToLower(mode)
		sb.WriteString(fmt.Sprintf(
			"set(CMAKE_RUNTIME_OUTPUT_DIRECTORY_%s ${CMAKE_SOURCE_DIR}/%s%s/%s/bin)\n",
			mode, outDir, platformPart, dir))
		sb.WriteString(fmt.Sprintf(
			"set(CMAKE_ARCHIVE_OUTPUT_DIRECTORY_%s ${CMAKE_SOURCE_DIR}/%s%s/%s/lib)\n",
			mode, outDir, platformPart, dir))
		sb.WriteString(fmt.Sprintf(
			"set(CMAKE_LIBRARY_OUTPUT_DIRECTORY_%s ${CMAKE_SOURCE_DIR}/%s%s/%s/lib)\n",
			mode, outDir, platformPart, dir))
	}
	sb.WriteString("\n")

	// 收集所有源文件
	sb.WriteString("# Source files\n")
	sb.WriteString("file(GLOB_RECURSE SRC_FILES\n")
	for _, sd := range cfg.SourceDirs {
		sb.WriteString(fmt.Sprintf("    ${CMAKE_SOURCE_DIR}/%s/*.cc\n", sd))
		sb.WriteString(fmt.Sprintf("    ${CMAKE_SOURCE_DIR}/%s/*.cpp\n", sd))
		sb.WriteString(fmt.Sprintf("    ${CMAKE_SOURCE_DIR}/%s/*.cxx\n", sd))
		sb.WriteString(fmt.Sprintf("    ${CMAKE_SOURCE_DIR}/%s/*.c\n", sd))
	}
	sb.WriteString(")\n\n")

	// 头文件目录
	sb.WriteString("# Include directories\n")
	// inc/ 和 extern_inc/ 是默认添加的
	for _, inc := range cfg.IncludeDirs {
		sb.WriteString(fmt.Sprintf("include_directories(${CMAKE_SOURCE_DIR}/%s)\n", inc))
	}
	sb.WriteString(fmt.Sprintf("include_directories(${CMAKE_SOURCE_DIR}/%s)\n", cfg.ExternIncDir))
	// 源文件目录也添加为 include 目录（内部头文件和源文件放在一起）
	for _, sd := range cfg.SourceDirs {
		sb.WriteString(fmt.Sprintf("include_directories(${CMAKE_SOURCE_DIR}/%s)\n", sd))
	}
	// 依赖（安装的包）提供的额外头文件目录
	for _, inc := range cfg.LegacyDeps.IncDirs {
		sb.WriteString(fmt.Sprintf("include_directories(%s)\n", cmakePath(inc)))
	}
	// 额外的头文件目录
	for _, extra := range cfg.ExtraIncludeDirs {
		sb.WriteString(fmt.Sprintf("include_directories(%s)\n", extra))
	}
	sb.WriteString("\n")

	// 库目录
	sb.WriteString("# Link directories\n")
	libDir := strings.TrimSpace(cfg.LibDir)
	if libDir == "" {
		libDir = "lib"
	}
	if layered {
		sb.WriteString(fmt.Sprintf(
			"link_directories(${CMAKE_SOURCE_DIR}/%s/${PM_TARGET_PLATFORM}/%s)\n", libDir, buildMode))
	} else {
		sb.WriteString(fmt.Sprintf(
			"link_directories(${CMAKE_SOURCE_DIR}/%s/%s)\n", libDir, buildMode))
	}
	// 依赖（安装的包）提供的额外库目录
	for _, dir := range cfg.LegacyDeps.LibDirs {
		sb.WriteString(fmt.Sprintf("link_directories(%s)\n", cmakePath(dir)))
	}
	for _, extra := range cfg.ExtraLibDirs {
		sb.WriteString(fmt.Sprintf("link_directories(%s)\n", extra))
	}
	sb.WriteString("\n")

	// 构建目标：targets 为空 / 单目标时由 generate_type 决定类型，多目标时按 targets 原样生成
	targets := effectiveTargets(cfg)
	sb.WriteString("# Build targets\n")
	hasExecutable := false
	for _, target := range targets {
		switch target.Type {
		case "executable":
			hasExecutable = true
			sb.WriteString(fmt.Sprintf("add_executable(%s", target.Name))
			if len(target.SourceFiles) > 0 {
				for _, sf := range target.SourceFiles {
					sb.WriteString(fmt.Sprintf("\n    ${CMAKE_SOURCE_DIR}/%s", sf))
				}
			} else if cfg.MainFile != "" {
				sb.WriteString(fmt.Sprintf("\n    ${CMAKE_SOURCE_DIR}/main/%s", cfg.MainFile))
			}
			sb.WriteString("\n    ${SRC_FILES}\n")
			sb.WriteString(")\n\n")

		case "static_lib", "library":
			sb.WriteString(fmt.Sprintf("add_library(%s STATIC\n    ${SRC_FILES}\n)\n\n", target.Name))

		case "share_lib":
			sb.WriteString(fmt.Sprintf("add_library(%s SHARED\n    ${SRC_FILES}\n)\n\n", target.Name))
		}
	}

	// -rdynamic 只对可执行文件有意义，库产物不需要（原先写在全局编译 flags 里）
	if hasExecutable {
		sb.WriteString("# Export symbols for executables (Linux only)\n")
		sb.WriteString("if(CMAKE_SYSTEM_NAME STREQUAL \"Linux\")\n")
		sb.WriteString("    set(CMAKE_EXE_LINKER_FLAGS \"${CMAKE_EXE_LINKER_FLAGS} -rdynamic\")\n")
		sb.WriteString("endif()\n\n")
	}

	// 为每个 target 添加头文件目录和链接库
	for _, target := range targets {
		sb.WriteString(fmt.Sprintf("# Include dirs for target %s\n", target.Name))
		for _, inc := range cfg.IncludeDirs {
			sb.WriteString(fmt.Sprintf("target_include_directories(%s PRIVATE ${CMAKE_SOURCE_DIR}/%s)\n",
				target.Name, inc))
		}
		sb.WriteString(fmt.Sprintf("target_include_directories(%s PRIVATE ${CMAKE_SOURCE_DIR}/%s)\n",
			target.Name, cfg.ExternIncDir))
		// 源文件目录也添加为 include 目录
		for _, sd := range cfg.SourceDirs {
			sb.WriteString(fmt.Sprintf("target_include_directories(%s PRIVATE ${CMAKE_SOURCE_DIR}/%s)\n",
				target.Name, sd))
		}
		// 依赖（安装的包）提供的额外头文件目录
		for _, inc := range cfg.LegacyDeps.IncDirs {
			sb.WriteString(fmt.Sprintf("target_include_directories(%s PRIVATE %s)\n",
				target.Name, cmakePath(inc)))
		}
		for _, extra := range cfg.ExtraIncludeDirs {
			sb.WriteString(fmt.Sprintf("target_include_directories(%s PRIVATE %s)\n",
				target.Name, extra))
		}

		if len(target.LinkLibs) > 0 {
			sb.WriteString(fmt.Sprintf("target_link_libraries(%s", target.Name))
			for _, lib := range target.LinkLibs {
				sb.WriteString(fmt.Sprintf("\n    %s", lib))
			}
			sb.WriteString("\n)\n")
		}
		sb.WriteString("\n")
	}

	// 旧版兼容：legacy deps（依赖安装时写入的链接库）
	if len(cfg.LegacyDeps.Libs) > 0 {
		targetNames := make([]string, 0, len(targets))
		for _, target := range targets {
			targetNames = append(targetNames, target.Name)
		}

		sb.WriteString("# Legacy dependencies\n")
		for _, name := range targetNames {
			sb.WriteString(fmt.Sprintf("target_link_libraries(%s", name))
			for _, lib := range cfg.LegacyDeps.Libs {
				sb.WriteString(fmt.Sprintf("\n    %s", lib))
			}
			sb.WriteString("\n)\n")
		}
		sb.WriteString("\n")
	}

	return sb.String()
}
