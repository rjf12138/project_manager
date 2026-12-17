# Windows 支持（本机构建 + 交叉编译目标）

> 状态：**W1、W2 已实现**（本机 Windows 运行 §2.1 ~ §2.6 + 平台维度与交叉编译 §3）；**W3 部分实现**（包侧 `manifest.platforms` / 安装回退 / `--platform` 已完成，内置 gtest 的 Windows 预编译产物待补）。相关文档：[platform.md](platform.md)（平台标识、目录布局、安装回退）、[../config.md](../config.md)、[../../usage.md](../../usage.md)。
>
> 决策：**两种场景都要**——(a) `pm` 在 Windows 10/11 上运行并构建本地项目；(b) 在 Linux 上交叉编译出 Windows 目标（`windows-amd64`）。

## 1. 现状与差距

`GOOS=windows GOARCH=amd64 go build ./...` 目前可以编译通过（纯 Go 层没有平台编译错误），
问题集中在运行时的外部命令、脚本与工具链约定：

| 位置 | 现状 | Windows 上的问题 |
|---|---|---|
| `core/project.go` `runShellCommand` | `$SHELL -c "cmake ..."`，缺省 `/bin/bash` | 无 `/bin/bash`，构建直接失败 |
| `core/project.go` `runBuildScript` | 用 `$SHELL` 执行 `.pmconfig/pre_build.sh` / `post_build.sh` | 同上；且只认 `.sh` |
| `core/cmake.go` `GenerateCMakeLists` | 硬编码 `-g -ggdb -O3 -march=native -rdynamic`，并覆盖 `CMAKE_CXX_FLAGS` | MSVC 不接受这些 flag；`-march=native` 还有可移植性问题（见 platform.md §10） |
| `core/project.go` `ResolveExecutable` | 只找 `<name>` / `<name>d`；回退扫描看 `Mode()&0111` | 找不到 `.exe`；Windows 没有执行权限位 |
| `core/builtin.go` `DetectCompiler` | 依次执行 `c++ --version` / `g++ --version` / `clang++ --version` | 缺 MSVC `cl` 探测（`cl` 不认 `--version`） |
| `tui/tui.go` `openInEditor` | `exec.LookPath("code")` + `cmd.Start()` | `code` 实际是 `code.cmd`，需经 `cmd /c` 或 PATHEXT 解析 |
| 仓库根 `build.sh` | bash 脚本（go build / pkgtool） | Windows 无 bash（除非 Git Bash），需要 PowerShell 版本 |
| 测试 | 多处 `t.Setenv("HOME", ...)` 隔离配置目录 | `os.UserHomeDir()` 在 Windows 读 `USERPROFILE`，测试会写到真实用户目录 |
| 内置包 | `BuiltinEntry.Built` 只有单个 `OS/Arch`，`Compatible()` 不匹配则回退源码本机构建 | 需要本机有 CMake + 编译器，否则内置 gtest 不可用 |

## 2. 场景 A：pm 在 Windows 本机运行

### 2.1 命令执行去 shell 化

新增 `runArgv(dir, name string, args []string, out, errW io.Writer) error`（`exec.Command` 直接传参数组），
`BuildWithWriter` 不再经 shell 拼接命令：

```go
runArgv(buildDir, "cmake", "-DCMAKE_BUILD_TYPE="+buildType, "..", out, errW)
runArgv(buildDir, "cmake", "--build", ".", out, errW)   // 多配置生成器时追加 --config
```

收益：跨平台一致、无引号/转义问题、避免 shell 注入。`runShellCommand` 仅在确实需要 shell 时保留（可删）。

### 2.2 构建钩子跨平台

钩子仍在 `.pmconfig/`，按扩展名决定执行器：

| 脚本 | 执行方式 |
|---|---|
| `pre_build.sh` / `post_build.sh` | `bash <script>`（`$SHELL`，找不到时给出提示） |
| `pre_build.bat` / `pre_build.cmd` | `cmd /c <script>` |
| `pre_build.ps1` / `post_build.ps1` | `powershell -NoProfile -ExecutionPolicy Bypass -File <script>` |

同一阶段按平台优先查找：Windows 顺序 `.bat` → `.cmd` → `.ps1` → `.sh`（Git Bash）；Unix 只找 `.sh`。
工作目录仍为项目根。钩子由**宿主**执行——交叉编译时也在宿主上跑。

### 2.3 可执行文件解析

- 候选名扩展为 `<name>`、`<name>.exe`、`<name>d`、`<name>d.exe`（后缀由目标平台决定）。
- 回退扫描不再用 `Mode()&0111`：按扩展名判断（Windows：`.exe/.bat/.cmd`；Unix：可执行位或常见无后缀二进制）。
- 后续与 `platform.md` 的“按目标平台查找可执行文件”统一（`ResolveExecutable(platform)`）。

### 2.4 CMake 生成适配

1. **flag 条件化**：`GenerateCMakeLists` 生成 `if(MSVC)` / `else()` 块；去掉（或默认关闭）
   `-march=native`、`-rdynamic`（`-rdynamic` 仅加可执行目标，`-march=native` 按 `platform.md §10` 改为可选配置）：

```cmake
if(MSVC)
    set(PM_CXX_FLAGS /EHsc /W3)
else()
    set(PM_CXX_FLAGS -g ... )   # 现有 GNU/Clang flags，-O 交给 CMAKE_BUILD_TYPE
endif()
string(REPLACE ";" " " PM_CXX_FLAGS "${PM_CXX_FLAGS}")
set(CMAKE_CXX_FLAGS "${CMAKE_CXX_FLAGS} ${PM_CXX_FLAGS}")
```

2. **输出目录兼容多配置生成器**：同时设置 `CMAKE_RUNTIME_OUTPUT_DIRECTORY_DEBUG/RELEASE`、
   `CMAKE_ARCHIVE_OUTPUT_DIRECTORY_DEBUG/RELEASE`、`CMAKE_LIBRARY_OUTPUT_DIRECTORY_DEBUG/RELEASE`，
   单配置生成器（Ninja / Makefiles）不受影响。

3. **生成器选择**：
   - 检测到 `ninja` 时优先 `-G Ninja`（单配置，行为与 Linux 一致）；
   - 否则 Windows 用默认 VS 生成器，执行 `cmake --build . --config Debug|Release`；
   - 允许环境变量 `PM_CMAKE_GENERATOR` 覆盖。

### 2.5 编译器探测与编辑器

- `DetectCompiler`：Windows 候选 `cl`（`cmd /c cl` 读取 stderr 版本）→ `g++` → `clang++`；Unix 保持 `c++` → `g++` → `clang++`。
- `openInEditor`：Windows 上 `code` 是 `code.cmd`，经 `cmd /c code <path>` 启动（或解析到 `code.cmd` 后交给 `cmd /c`）；
  `PM_EDITOR` 行为不变。

### 2.6 构建脚本与测试

- 新增 `build.ps1`：与 `build.sh` 对齐（`build` / `rebuild` / `clean` / `test` / `run` / `thirdparty`），
  产物 `output/<mode>/bin/pm.exe`；`build.bat` 可作为调用 PowerShell 的薄包装。
- `core.ConfigRoot()` 支持环境变量 `PM_CONFIG_ROOT` 覆盖；测试统一用它隔离配置目录（Unix 的 `HOME` 仍可用）。
- 测试里的假编辑器脚本在 Windows 用 `.bat` 分支；`os.Chmod` 相关断言按平台跳过。

### 2.7 内置包

- `pkgtool` 在 Windows 上跑通（复用同一份 Go 代码，由 `build.ps1 thirdparty` 调用）。
- 短期：`BuiltinEntry.Compatible()` 在 Windows 上 OS 不匹配 → 源码本机构建（要求 CMake + 编译器）。
- 推荐（与 `platform.md` 对齐）：内置清单支持多平台条目——一个 `.pm` 用 `lib/<platform>/<mode>/` 放多平台库，
  `BuiltinEntry` 增加 `platforms`；Windows 版二进制内嵌 `windows-amd64` 产物，开箱即用。

### 2.8 最低环境

Windows 10/11 + Windows Terminal；CMake ≥ 3.10；Ninja（推荐）或 VS Build Tools / MinGW-w64；
Go ≥ 1.19（如需 `exec.LookPath` 对 `.cmd`/PATHEXT 的支持）。

## 3. 场景 B：Linux 上交叉编译 Windows 目标

平台标识、配置字段、目录分层、包安装回退**沿用 `platform.md` 设计**，这里只补 Windows 特有部分。

### 3.1 配置与目录

```json
{
  "target_platform": "windows-amd64",
  "platforms": ["linux-amd64", "windows-amd64"]
}
```

- 未声明 `platforms`（绝大多数项目）：目录保持 `lib/<mode>`、`output/<mode>/bin|lib`，零改动（`platform.md §6`）。
- 声明多平台：`lib/<platform>/<mode>`、`output/<platform>/<mode>/bin|lib`。
- `pm build --platform windows-amd64` 选择目标平台；未指定时用 `target_platform` 或宿主平台。

### 3.2 工具链（MinGW-w64 优先）

- Linux 安装：`apt install mingw-w64`（提供 `x86_64-w64-mingw32-gcc/g++/ar/windres`）。
- 自动探测前缀 `x86_64-w64-mingw32-`，调用 cmake 时传：

```text
-DCMAKE_SYSTEM_NAME=Windows
-DCMAKE_C_COMPILER=x86_64-w64-mingw32-gcc
-DCMAKE_CXX_COMPILER=x86_64-w64-mingw32-g++
-DCMAKE_RC_COMPILER=x86_64-w64-mingw32-windres
-DCMAKE_FIND_ROOT_PATH_MODE_PROGRAM=NEVER
```

  或写入一次性 toolchain 文件（`build/toolchain-windows-amd64.cmake`）并用 `-DCMAKE_TOOLCHAIN_FILE=` 传入
  （回答 `platform.md §13-4`：自动生成优先，同时允许自定义覆盖）。
- 自定义工具链：项目配置 `toolchains: {"windows-amd64": "cmake/toolchains/mingw.cmake"}`
  （或环境变量 `PM_TOOLCHAIN_windows-amd64`）显式指定，优先于内置探测。
- 探测不到工具链时报错并给出安装提示，不静默降级。
- Clang/LLVM（`clang-cl` + MSVC 头文件/库）列为后续阶段，不阻塞 MinGW 方案。
- 交叉编译产物自带 `.exe` 后缀（由 `CMAKE_SYSTEM_NAME=Windows` 决定）；flags 由 §2.4 的条件块在 CMake
  配置时按编译器自动选择（MinGW 走 `else()` 分支）。

### 3.3 命令语义

- `pm build [proj] --platform windows-amd64`：生成/构建 Windows 产物。
- `pm clean` 按目标平台清理（多平台项目只清 `output/<platform>`）。
- `pm run`：目标平台 ≠ 宿主时报错（后续可选支持 `wine`）。
- `pm deps install` / `pm pkg install`：用同一 `--platform` 选择对应平台的库（`platform.md §5`）。
- 构建钩子仍在宿主执行。

### 3.4 依赖与内置包

- 交叉编译需要包的 `windows-amd64` 库：`manifest.platforms` 声明、`lib/<platform>/<mode>` 布局沿用 `platform.md`。
- 交叉打包示例：在 Linux 上用交叉工具链构建后 `pm pkg create ... --platform windows-amd64`。
- 内置 gtest：在 Linux 上交叉构建 `windows-amd64` 的 `.pm`，与桌面平台产物一起进入内置清单（多平台条目，见 §2.7）。

## 4. 代码改动点

| 文件 | 改动 |
|---|---|
| `go/core/project.go` | 新增 `runArgv`；`BuildWithWriter` 直调 cmake；钩子按扩展名执行并查找多后缀；`ResolveExecutable` 加 `.exe` 与目标平台参数 |
| `go/core/cmake.go` | 条件化 flags（MSVC/GNU/Clang）；输出目录 `_DEBUG`/`_RELEASE`；生成器选择；toolchain 参数 |
| `go/core/builtin.go` | `DetectCompiler` 加 MSVC；`Compatible` 支持多平台；内置清单 `platforms` |
| `go/core/platform.go`（新，见 platform.md） | 平台解析、宿主探测、目录/后缀 helper |
| `go/tui/tui.go` | `openInEditor` Windows 分支 |
| `go/core/solution.go` | `ConfigRoot()` 支持环境变量 `PM_CONFIG_ROOT` |
| `build.ps1`（新） | 与 `build.sh` 等价的构建入口 |
| 测试 | 平台分支、`.bat` 假编辑器、`PM_CONFIG_ROOT` 隔离、交叉构建冒烟 |

## 5. 分阶段

1. **W1 本机 Windows 可用（2~4 人日）**：§2.1 ~ §2.6（不含内置多平台）；Windows 上 `init/build/run/clean/TUI` 冒烟 + 现有 Linux 测试全绿。
2. **W2 交叉编译（2~3 人日）**：结合 `platform.md` 阶段 2（项目平台字段、目录分层、`--platform`）与 MinGW toolchain；
   `pm build --platform windows-amd64` 产出有效 PE `.exe`。
3. **W3 包与内置包多平台（1~2 人日）**：`pm pkg create/install --platform`、内置 gtest 的 Windows 产物。

## 6. 测试矩阵

| 环境 | 用例 |
|---|---|
| Windows 10/11 + VS Build Tools（有/无 Ninja） | `init → build → run → clean`；`pm pkg install gtest`；hooks `.bat`/`.ps1`；TUI 冒烟 |
| Windows + MinGW-w64 | 同上 |
| Linux（宿主） | 现有全部单测；`GOOS=windows` 编译检查 |
| Linux + MinGW-w64 | `pm build --platform windows-amd64`（可执行 + 静态库）；产物可被 `file` 识别为 PE32+ |
| Linux（无工具链） | 明确报错 + 安装提示 |

## 7. 风险与未决

1. VS 生成器的多配置行为（`--config`、输出目录变量）需真机验证。
2. 内置包清单“单份 vs 多平台”的结构取舍，建议与 `platform.md` 的 `lib/<platform>/<mode>` 统一。
3. 重新生成 `CMakeLists.txt` 会去掉 `-march=native`（性能略降，见 `platform.md §13-5`），需要迁移说明。
4. 是否支持 `wine` 运行跨平台产物（默认不做）。
5. `go.mod` 的 Go 版本是否升级到 1.19+（涉及 PATHEXT 处理）；升级前 `openInEditor` 需手写候选查找。
