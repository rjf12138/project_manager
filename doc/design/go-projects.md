# Go 项目支持

> 状态：**已实现（G1~G3）**。相关文档：[windows.md](windows.md)（`.exe` / 目标平台）、[sln.md](sln.md)（混合语言解决方案）、[../config.md](../config.md)、[../../usage.md](../../usage.md)。
>
> 决策：**Go 项目的依赖交给 `go` 工具链**（`go.mod` / `go get` / `go mod tidy`），`pm` 不接管、不打包 Go 模块。

## 1. 目标与非目标

目标：
- `pm` 能创建 / 加载 / 构建 / 运行 / 清理 Go 项目；
- 复用现有能力：构建模式、`output/<mode>/bin` 约定、构建钩子、TUI、`--platform` 交叉编译、`.pmsln` 解决方案；
- Go 项目与 C++ 项目在同一套 CLI / TUI 下体验一致。

非目标：
- 接管 Go 依赖（`pm deps` / `pm pkg` 不用于 Go 项目）；
- 替代 Go 工具链（`go test`、`go vet`、`go generate` 等由用户直接使用）；
- 把 Go 模块打包成 `.pm` 分发。

## 2. 配置设计

沿用 `build_system` 字段分派（当前该字段只有默认值，尚无分派逻辑）：

| `build_system` | 行为 |
|---|---|
| 空 / `"cmake"` | 现有 C/C++ CMake 流程（向后兼容） |
| `"go"` | Go 工具链流程（本文档） |

`ProjectConfig` 新增可选 Go 配置块：

```json
{
  "build_system": "go",
  "language": "GO",
  "go": {
    "entry": "./main",
    "build_tags": [],
    "extra_args": [],
    "ldflags": ""
  }
}
```

| 字段 | 默认 | 说明 |
|---|---|---|
| `go.entry` | 由 `main_file` 所在目录推导（`main/main.go` → `./main`），否则 `"."` | `go build` 的包路径（相对项目根） |
| `go.build_tags` | 空 | 生成 `-tags=a,b` |
| `go.extra_args` | 空 | 追加到 `go build` 参数后（高级用法） |
| `go.ldflags` | 空 | 追加 `-ldflags`；release 默认 `-s -w` |

- `cxx_standard`、`cmake_minimum_version`、`generate_type`、`targets`、`deps.*` 对 Go 项目无意义：
  加载时忽略、不删除（保持配置可迁移）。
- 新建默认值：`build_system: "go"`、`language: "GO"`、`main_file: "main.go"`、`source_dirs: ["."]`。
- 旧配置（`build_system` 为空）继续按 `cmake` 处理。

## 3. 创建与加载

### 3.1 `pm init <name> [parent] --type go`

生成骨架（不调用 `go mod init`，直接写文件，无 go 环境也能初始化）：

```
<name>/
├── .pmconfig/config.json     # build_system: "go" 的默认配置
├── go.mod                    # module <name> / go <版本>
├── main/main.go              # package main；打印 Hello from <name>!
├── inc/  src/  doc/          # 与 C++ 项目一致的其余目录（可空）
```

`pm init` 新增 `--type cpp|go`（默认 `cpp`）。

### 3.2 `pm load <path>`

- 有 `.pmconfig/config.json`：按配置加载（不变）；
- 没有配置但存在 `go.mod`：自动生成默认 Go 配置并注册（推荐行为；实现时可按反馈加开关）。

## 4. 构建 / 运行 / 清理

### 4.1 构建器分派

按 `build_system` 分派（建议抽 `Builder` 接口，`cmake` 与 `go` 两个实现）：

```go
func (p *Project) BuildWithWriter(rebuild bool, out, errW io.Writer) error {
    switch p.buildSystem() { // "" / "cmake" -> cmake; "go" -> go
    case "go":
        return p.buildGo(rebuild, out, errW)
    default:
        return p.buildCMake(rebuild, out, errW)
    }
}
```

### 4.2 Go 构建参数映射

工作目录：项目根；产物：`output/<mode>/bin/<name>[.exe]`（目录不存在时创建，保持与 C++ 相同的布局）。

| 项 | 参数 |
|---|---|
| debug | `go build -o <output/debug/bin/name> -gcflags=all=-N -l <entry>` |
| release | `go build -o <output/release/bin/name> -trimpath -ldflags="-s -w" <entry>`（`ldflags` 作为单个参数传递） |
| build_tags | `-tags=<a,b>` |
| 目标平台 | 环境变量 `GOOS` / `GOARCH`（由 `--platform` 解析，见 `platform.md`）；`CGO_ENABLED` 默认 `0`，需要 CGO 时由配置显式开启 |
| 额外 | `go.extra_args` 原样追加 |

- 产物后缀由目标平台决定：`windows-*` → `.exe`，其余无后缀。
- 构建前后钩子复用 `.pmconfig/pre_build.*` / `post_build.*`（含 `windows.md §2.2` 的跨平台扩展）。
- 错误场景：`go` 不在 `PATH` → 提示需要安装 Go 工具链；缺 `go.mod` → 提示先在项目根运行 `go mod init`。
- `rebuild`（`-r`）：Go 没有 `build/` 中间目录；`-r` 等价于清掉旧产物后全量构建（`go build` 自身有构建缓存）。
- `Clean`：复用现有实现（删除 `output/` 与 `build/`）。

### 4.3 运行与清理

- `pm run`：复用 `ResolveExecutable`（按模式、按目标平台后缀查找），直接执行产物；`run_args` / `-- args` 生效。
- `pm clean`：复用现有 `Clean()`；Go 构建缓存位于系统 `GOCACHE`，不清。

## 5. 依赖管理边界

| 命令 | 对 Go 项目的行为 |
|---|---|
| `pm deps install/add/remove/list/update/rollback` | 提示“Go 项目请使用 go 工具链管理依赖（go get / go mod tidy）”，返回错误（退出码 1），不修改任何文件 |
| `pm pkg install` 到 Go 项目 | 同上提示（`.pm` 包是 C/C++ 头文件 + 库，不适用于 Go） |
| TUI 配置页 Dependencies 行 | Go 项目隐藏 |
| `go.mod` / `go.sum` | 完全由 `go` 工具链维护，`pm` 只读不写 |

## 6. TUI 适配

- **配置页动态行**（关键改造）：现在 `configRow*` 常量与 `renderConfigPage` 的行序一一对应，且全是 C++ 专用。
  改为按项目类型生成可编辑行列表（行结构含 key / label / value / action）：
  - Go 项目显示：Name、Version、Path、Build Mode、Go Entry、Build Tags、Main File；
  - 隐藏：Generate Type、C++ Standard、Libraries、Lib Dirs、Include Dirs、Source Dirs、Dependencies。
- 主菜单 / 项目详情：显示 `Version: ... | Go | <build_system>`，不再打印 `C++17`。
- 构建页 / 构建日志页与项目类型无关，直接复用。
- `ScanMainFiles`：Go 项目扫描 `main/*.go`（用于配置页选择入口文件）。
- 其他 C++ 快捷操作（如 `cycleGenerateType`）对 Go 项目不生效。

## 7. CLI 汇总

```text
pm init <name> [parent] [--type go|cpp]
pm build [name] [-t debug|release] [-r] [--platform <os>-<arch>]
pm run [name] [-- args...]
pm clean [name]
pm list             # 增加类型列（C++ / Go）
```

## 8. 代码改动点

| 文件 | 改动 |
|---|---|
| `go/core/project.go` | `ProjectConfig` + `GoOptions`；`DefaultConfig` / `CreateProject` 按类型；`BuildWithWriter` 分派；`buildSystem()` helper；`ScanMainFiles` 按类型扫描 |
| `go/core/build_go.go`（新） | `buildGo`：参数拼装（debug/release/tags/extra_args）、环境变量（GOOS/GOARCH/CGO）、输出目录、钩子 |
| `go/core/project.go` | `writeMainTemplate` 按类型生成 `main.go` + `go.mod` |
| `go/cmd/cli.go` | `cmdInit --type`；`pm deps` / `pm pkg` 对 Go 项目的提示；`pm list` 类型列 |
| `go/tui/tui.go` | 配置页动态行；主菜单信息按类型展示；隐藏无关行 |
| 测试 | Go 项目 `init/build/run` 端到端（`go` 可用时）；配置页渲染断言；`deps` 提示断言 |

## 9. 分阶段与验收

1. **G1（1.5 天）**：配置分派 + `buildGo` + 运行/清理 + CLI/init 模板。
   验收：`pm init demo --type go && pm build demo && pm run demo`。
2. **G2（1.5 天）**：TUI 动态行与信息展示、`pm load` 自动识别 `go.mod`、`pm deps` 提示。
   验收：TUI 配置页对 Go 项目正常显示/编辑/保存，不崩溃。
3. **G3（0.5 天）**：与 `--platform` 对接交叉编译（`GOOS/GOARCH`，Windows 产出 `.exe`）。
   验收：Linux 上 `pm build demo --platform windows-amd64` 产出 `.exe`。

## 10. 风险与未决

1. TUI 配置页是多语言适配中改动最大的一块（现有常量与 C++ 行序强耦合）。
2. `pm init --type go` 写入 `go.mod` 的 Go 版本取值：未检测到 go 时用默认值（如 `1.21`）。
3. `go.entry` 与 `main_file` 的关系：建议 TUI 只编辑 `main_file`，`entry` 自动推导，保留 `go.entry` 作为高级覆盖。
4. 是否在 `pm` 内提供 `pm test`（Go：`go test ./...`）：后置，不在本期。
