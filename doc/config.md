# 项目配置参考（`.pmconfig/` 目录）

每个项目在**根目录**的 `.pmconfig/` 目录保存 pm 相关的全部配置：

```
<project>/.pmconfig/
├── config.json       # 主配置（JSON）
├── pre_build.sh      # 可选：构建前脚本
└── post_build.sh     # 可选：构建后脚本
```

主配置由 `pm init` 生成，之后可以用 TUI 的 Configure 页面修改，也可以直接用编辑器改
（改完 `pm build` 会重新生成 `CMakeLists.txt`）。

**主配置位置**：`<project>/.pmconfig/config.json`
**兼容**：早期单文件 `<project>/.pmconfig`、旧版 `<project>/config/.pmproject` 仍可读取；
保存配置时会自动迁移为目录格式（旧文件保留不删，确认无误后可手动删除）
**生成**：`pm init` 按默认值创建；`pm build` 读取它生成 `<project>/CMakeLists.txt`

---

## 1. 字段一览

### 基本信息

| 字段 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `name` | string | 项目名 | 同时作为默认构建目标名 |
| `version` | string | `"0.1.0"` | 传给 CMake 的 `project(... VERSION ...)` |
| `path` | string | 创建时的绝对路径 | 加载项目时自动写入，**不用手改** |
| `uuid` | string | 自动生成 | 项目唯一标识 |
| `build_system` | string | `"cmake"` | 构建系统：`cmake`（C/C++，默认）或 `go`（Go 工具链） |
| `cmake_minimum_version` | string | `"3.10"` | `cmake_minimum_required` |
| `language` | string | `"CXX"` | CMake `project(... LANGUAGES ...)` |
| `cxx_standard` | int | `17` | 生成 `CMAKE_CXX_STANDARD`（`language` 为 `CXX` 且 > 0 时） |
| `target_platform` | string | 空（宿主平台） | 当前目标平台 `<os>-<arch>`（如 `windows-amd64`）；决定目录、可执行文件后缀与构建工具链 |
| `platforms` | []string | 空 | 声明多平台；非空时启用 `lib/<platform>/<mode>/` 与 `output/<platform>/<mode>/` 分层目录 |
| `toolchains` | map[string]string | 空 | 自定义 CMake 工具链文件（平台 → 相对项目根或绝对路径）；优先于内置 MinGW 探测 |

### 目录（相对项目根，生成时会加 `${CMAKE_SOURCE_DIR}/` 前缀）

| 字段 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `source_dirs` | []string | `["src"]` | 递归收集其中的 `.cc/.cpp/.cxx/.c`，同时作为头文件搜索路径 |
| `include_dirs` | []string | `["inc"]` | 本项目对外头文件目录 |
| `extern_inc_dir` | string | `"extern_inc"` | 外部依赖头文件目录（包管理器写入） |
| `lib_dir` | string | `"lib"` | 外部库根目录；单平台使用 `lib/<build_mode>/`，多平台使用 `lib/<platform>/<build_mode>/` |
| `output_dir` | string | `"output"` | 产物根目录；单平台使用 `output/<build_mode>/`，多平台使用 `output/<platform>/<build_mode>/` |

> 这几个字段**必须写相对路径**：生成器一律拼成 `${CMAKE_SOURCE_DIR}/<值>`。
> 需要绝对路径时用下面的 `extra_include_dirs` / `extra_lib_dirs`。

### 构建

| 字段 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `build_mode` | string | `"debug"` | `debug` 或 `release`，决定 `output/<mode>/`、`lib/<mode>/` 与编译选项 |
| `main_file` | string | `"main.cc"` | `main/` 目录下的入口文件名 |
| `run_args` | string | 空 | `pm run` 传给程序的参数（`pm run App -- args` 会写回这里） |
| `generate_type` | string | `"executable"` | `executable` / `static_lib` / `share_lib`；**单目标或未配置 `targets` 时决定生成类型** |
| `build_options` | object | 见下 | 按构建模式的宏与优化选项 |
| `targets` | []Target | 一个可执行目标 | 多目标配置；单目标时其 `type` 由 `generate_type` 同步，见下 |

`build_options` 默认值：

```json
{
  "debug":   { "defines": ["DEBUG"],  "optimization": "-O0" },
  "release": { "defines": ["NDEBUG"], "optimization": "-O3" }
}
```

生成时取**当前 `build_mode` 对应**的那一组：
- `defines`：GNU/Clang 展开成 `-D<名字>`，MSVC 展开成 `/D<名字>`；
- `optimization`、`extra_flags`：只写入 GNU/Clang 分支，追加在内置的 `-g -ggdb`（debug）或 `-O3`（release）之后；
- `extra_flags` 用于显式追加平台相关的编译选项，例如 `"-march=native"`（默认不再内置，保证产物可移植）。

生成的 CMakeLists 用 `if(MSVC) ... else() ... endif()` 区分两套编译旗标（MSVC 分支为 `/EHsc /W3` + `/D...`）。

`targets[]`：

| 字段 | 说明 |
|---|---|
| `name` | 目标名 |
| `type` | `executable`、`static_lib`（别名 `library`）、`share_lib` |
| `source_files` | 额外源文件（相对项目根）；为空时用 `main_file` |
| `link_libraries` | 该目标额外链接的库 |

`targets` 为空时会用 `name` 生成一个默认可执行目标。

### 多平台（交叉编译）

| 字段 | 说明 |
|---|---|
| `platforms` | 项目要构建的平台列表（如 `["linux-amd64", "windows-amd64"]`）；非空时启用分层目录：`lib/<platform>/<mode>/`、`output/<platform>/<mode>/{bin,lib}`、`build/<platform>/`，`lib_dir`/`output_dir` 下的布局随之变化 |
| `target_platform` | 当前目标平台（`<os>-<arch>`）；未设置时为宿主平台。`pm build --platform <os>-<arch>` 可在构建时覆盖 |
| `toolchains` | 自定义 CMake 工具链文件（如 `{"windows-amd64": "cmake/mingw.cmake"}`）。未配置时，目标为 `windows-*` 会自动探测 MinGW-w64（`x86_64-w64-mingw32-*` 等）并生成 `build/<platform>/toolchain-<platform>.cmake` 临时工具链；其它交叉平台需自行提供 |

平台标识规范：`<os>-<arch>`，大小写与常见别名会归一化（如 `windows-x64` → `windows-amd64`、
`linux-aarch64` → `linux-arm64`、`macos-arm64` → `darwin-arm64`）。

> 未声明 `platforms` 的项目保持原有单平台目录，完全兼容；此时使用 `--platform` 指定非宿主平台会报错并提示先声明 `platforms`。
> 目标平台与宿主不同时，`pm run` 会拒绝直接运行（交叉编译产物需在目标机器运行）。

### Go 项目（`build_system: "go"`）

| 字段 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `go.module_dir` | string | 空（项目根） | `go.mod` 所在目录（相对项目根），适合 `go.mod` 不在项目根的仓库（如本仓库的 `go/`） |
| `go.entry` | string | 由 `main_file` 所在目录推导，缺省 `.` | `go build` 的包路径（相对 `go.module_dir`），如 `./main`、`.` |
| `go.build_tags` | []string | 空 | 构建标签（`-tags`） |
| `go.extra_args` | []string | 空 | 追加到 `go build` 参数 |
| `go.ldflags` | string | 空 | 追加 `-ldflags`（release 模式自动加 `-s -w`） |

Go 项目的依赖由 `go` 工具链（`go.mod` / `go get` / `go mod tidy`）管理，`pm deps` / `pm pkg install` 不适用于 Go 项目。
构建产物同样输出到 `output/<mode>/bin/<name>`（Windows 目标为 `<name>.exe`），`pm build --platform` 通过 `GOOS`/`GOARCH` 交叉编译。
`pm init <name> --type go` 会生成 `.pmconfig/config.json`、`go.mod` 与 `main/main.go`；对仅有 `go.mod` 的目录执行 `pm load` 也会自动生成默认 Go 配置。

### 依赖

| 字段 | 类型 | 说明 |
|---|---|---|
| `dependencies` | []Dependency | 声明的依赖：`name` / `version` / `lib_type` |
| `deps.libs` | []string | 链接库名 → `target_link_libraries` |
| `deps.inc_dirs` | []string | 依赖提供的额外头文件目录 |
| `deps.lib_dirs` | []string | 依赖提供的额外库目录 |
| `deps.src_dirs` | []string | 预留字段，当前未使用 |
| `extra_include_dirs` | []string | 额外头文件目录，**按原样写入**（可写绝对路径） |
| `extra_lib_dirs` | []string | 额外库目录，**按原样写入**（可写绝对路径） |

`deps.*` 由包管理器维护，`pm pkg install` / `deps add` / `deps remove` 会自动增删；
也可以在 TUI 的 `Include Dirs` / `Lib Dirs` 页面手工编辑。
`extra_*` 则是纯手工字段，包管理器不会动它。

---

## 2. 完整示例

```json
{
  "name": "myapp",
  "version": "0.1.0",
  "path": "/home/me/work/myapp",
  "uuid": "8e5c1f7a-1d2b-4c3e-9f10-2a3b4c5d6e7f",
  "build_system": "cmake",
  "cmake_minimum_version": "3.10",
  "language": "CXX",
  "cxx_standard": 17,

  "source_dirs": ["src"],
  "include_dirs": ["inc"],
  "extern_inc_dir": "extern_inc",
  "lib_dir": "lib",
  "output_dir": "output",

  "main_file": "main.cc",
  "run_args": "",
  "build_mode": "debug",
  "generate_type": "executable",

  "dependencies": [
    { "name": "greeter", "version": "1.0.0", "lib_type": "static" }
  ],
  "deps": {
    "libs": ["greeter"],
    "inc_dirs": [],
    "lib_dirs": []
  },

  "build_options": {
    "debug":   { "defines": ["DEBUG"],  "optimization": "-O0" },
    "release": { "defines": ["NDEBUG"], "optimization": "-O3" }
  },

  "targets": [
    {
      "name": "myapp",
      "type": "executable",
      "source_files": ["main/main.cc"]
    }
  ],

  "extra_include_dirs": [],
  "extra_lib_dirs": []
}
```

---

## 3. 配置项 → 生成的 CMake

| 配置 | 生成的 CMakeLists.txt |
|---|---|
| `cmake_minimum_version` | `cmake_minimum_required(VERSION ...)` |
| `name` / `version` / `language` | `project(... VERSION ... LANGUAGES ...)` |
| `cxx_standard` | `set(CMAKE_CXX_STANDARD ...)` |
| `build_options[build_mode]` | `if(MSVC)` / `else()` 两套 `PM_CXX_FLAGS`（MSVC：`/EHsc /W3` + `/D...`；其它：`-g -ggdb` 或 `-O3` + 优化选项 / `extra_flags` / `-D...`），追加到 `CMAKE_CXX_FLAGS` |
| `output_dir` + `build_mode` | `EXECUTABLE_OUTPUT_PATH` / `LIBRARY_OUTPUT_PATH`（单配置）；同时生成 `CMAKE_RUNTIME/ARCHIVE/LIBRARY_OUTPUT_DIRECTORY_DEBUG\|RELEASE`（多配置生成器，如 Visual Studio） |
| `source_dirs` | `file(GLOB_RECURSE SRC_FILES ...)` |
| `include_dirs` / `extern_inc_dir` / `source_dirs` | `include_directories(...)` + `target_include_directories(...)` |
| `deps.inc_dirs` / `extra_include_dirs` | 同上（前者相对路径加前缀，后者原样） |
| `lib_dir` + `build_mode` | `link_directories(${CMAKE_SOURCE_DIR}/lib/<mode>)` |
| `deps.lib_dirs` / `extra_lib_dirs` | `link_directories(...)` |
| `targets[]` / `generate_type` | `add_executable` / `add_library(STATIC\|SHARED)`；单目标或未配置 `targets` 时以 `generate_type` 为准，多目标时按各自 `type` |
| `deps.libs` | `target_link_libraries` |
| `main_file` | `targets[].source_files` 为空时作为入口源文件 |

另外生成器会固定加入 `set(CMAKE_DEBUG_POSTFIX d)`，并内置一组编译旗标
（debug 为 `-g -ggdb`，release 为 `-O3`）。`-rdynamic` 只写入 Linux 可执行目标的
`CMAKE_EXE_LINKER_FLAGS`，库目标不再携带它；`-march=native` 默认不启用，需要时用
`extra_flags` 显式指定。

---

## 4. 构建前后脚本

在 `.pmconfig/` 下放置脚本文件即可在构建流程中插入自定义动作（生成代码、拷贝资源、上传产物等）：

```
<project>/.pmconfig/
├── config.json
├── pre_build.sh      # 构建前执行（可选；Windows 也可用 pre_build.bat / .cmd / .ps1）
└── post_build.sh     # 编译成功后执行（可选；Windows 也可用 post_build.bat / .cmd / .ps1）
```

脚本就是普通的 shell 脚本，多步操作直接写在同一个文件里：

```bash
#!/bin/bash
# .pmconfig/pre_build.sh
cmake -P scripts/gen_version.cmake
mkdir -p generated
```

```bash
#!/bin/bash
# .pmconfig/post_build.sh
cp output/debug/bin/myapp ./myapp.bin
```

Windows 上也可以写批处理 / PowerShell 脚本（文件名前缀相同）：

- `pre_build.bat` / `post_build.bat`（或 `.cmd`）：用 `cmd /c` 执行；
- `pre_build.ps1` / `post_build.ps1`：用 `powershell -NoProfile -ExecutionPolicy Bypass -File` 执行；
- `.sh` 脚本：Unix 用 `$SHELL`（默认 `/bin/bash`）；Windows 需要 Git Bash 等 `bash`。

Windows 查找优先级为 `.bat` → `.cmd` → `.ps1` → `.sh`；其它平台只识别 `.sh`。

执行规则：

| 项 | 规则 |
|---|---|
| 触发方式 | 文件存在即执行，不存在则静默跳过 |
| 执行时机 | `pre_build.*`：清理（`-r`）之后、cmake 配置之前；`post_build.*`：编译成功后 |
| 工作目录 | 项目根目录 |
| 解释器 | `.sh` → `$SHELL`（未设置时 Unix 用 `/bin/bash`，Windows 用 `bash`）；`.bat`/`.cmd` → `cmd /c`；`.ps1` → `powershell -File`（无需 `chmod +x`） |
| 平台 | 钩子由**宿主**执行；交叉编译时也在宿主上运行 |
| 失败处理 | `pre_build.*` 失败立即中止，不再执行 cmake；`post_build.*` 失败时构建返回错误（产物已生成） |
| 输出 | stdout/stderr 写入构建日志，TUI 的 Build Log 页面可见 `[pre-build]` / `[post-build]` 前缀 |

`pm build`、`pm -r`、TUI 的 Build / Rebuild 都走同一条构建流程，因此脚本都会执行。

示例构建日志：

```
[pre-build] /path/to/myapp/.pmconfig/pre_build.sh
-- Configuring done
-- Generating done
...
[100%] Built target myapp
[post-build] /path/to/myapp/.pmconfig/post_build.sh
```

---

## 5. 与 TUI 配置页的对应

| TUI 显示项 | 配置字段 | 快捷键 |
|---|---|---|
| Name / Version / Path | `name` / `version` / `path` | —（只读展示） |
| Build Mode | `build_mode` | `b` 切换 |
| Target Platform | `target_platform` | `p` 在可选平台间循环（已声明 `platforms` 时在声明列表内循环；未声明时选跨平台目标会把宿主平台与目标平台写入 `platforms`） |
| Platforms | `platforms` | `enter` 进入子页面增删改（平台标识会规范化为 `<os>-<arch>`） |
| Toolchains | `toolchains` | `enter` 编辑（条目格式 `platform=path`，如 `windows-amd64=cmake/mingw.cmake`；仅 C++ 项目显示） |
| Generate Type | `generate_type` | `g` 切换（单目标时决定实际生成类型） |
| C++ Standard | `cxx_standard` | — |
| Extra Flags | `build_options.<mode>.extra_flags` | `enter` 编辑当前构建模式的额外编译旗标（如 `-march=native`） |
| Main File | `main_file` | `f` 在 `main/` 下扫描到的文件间循环 |
| Go Module Dir / Go Entry / Build Tags / Go LDFlags / Go Extra Args | `go.module_dir` / `go.entry` / `go.build_tags` / `go.ldflags` / `go.extra_args` | `enter` 编辑（仅 Go 项目显示；module_dir / entry / ldflags 为单值输入，tags / extra args 为列表） |
| Dependencies | `dependencies` | `enter` 进入依赖管理页（查看状态 / 安装 / 重装 / 卸载） |
| Libraries | `deps.libs` | `enter` 进入子页面增删改 |
| Lib Dirs | `deps.lib_dirs` | 同上 |
| Include Dirs | `deps.inc_dirs` | 同上 |
| Source Dirs | `source_dirs` | 同上 |

`Libraries` / `Lib Dirs` / `Include Dirs` 三项由 `pm pkg install` 自动填充，一般无需手工维护。

---

## 6. 已知限制

| 项 | 说明 |
|---|---|
| `deps.src_dirs` | 预留字段，代码中未被使用。 |
| `build_system` | 预留字段，目前只支持 `cmake`。 |
| 绝对路径 | 只有 `extra_include_dirs` / `extra_lib_dirs` 支持绝对路径；其余目录字段都会被拼上 `${CMAKE_SOURCE_DIR}/`。 |
| 编译旗标 | `-march=native`、`-rdynamic` 等内置旗标目前硬编码，无法通过配置关闭。 |
| 跨平台 | 配置里没有 OS/架构维度，一个项目的产物只对应构建机；设计稿见 [design/platform.md](design/platform.md)。 |
