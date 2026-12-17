# 解决方案文件（`.pmsln`）

> 状态：**S1/S2 已实现**（`.pmsln` 读写/校验/拓扑、`pm sln init/add/remove/list/build/clean/run`、配置内存覆盖）；**S3 部分实现**（独立解决方案 TUI `pm sln tui` / `pm sln open`、最近使用解决方案注册表与选择/切换列表已完成，与单项目 TUI 隔离；项目引用自动注入、并行构建未实现）。相关文档：[../config.md](../config.md)、[../../usage.md](../../usage.md)、[go-projects.md](go-projects.md)、[windows.md](windows.md)。
>
> 决策：使用**自有格式**（JSON），不兼容 VS `.sln`。

## 1. 目标与非目标

目标：
- 用一个解决方案文件把多个项目组织在一起（C++ / Go 可混合，可跨平台）；
- 定义解决方案级配置（debug/release）→ 各项目构建模式映射、启动项目、项目间依赖与构建顺序；
- 随仓库提交、路径相对、可跨机器/跨平台解析；
- 保持现有单项目能力（`pm build <name>` / `pm run` / TUI）不受影响。

非目标：
- 兼容或导入 VS `.sln` / MSBuild；
- 替代 `~/.project_manager/solution.json` 全局注册表。

## 2. 与现有 `Solution`（全局注册表）的关系

| 对象 | 位置 | 职责 |
|---|---|---|
| `core.Solution`（现状） | `~/.project_manager/solution.json` | 全局注册表：已注册项目绝对路径 + 活动项目；`pm build <name>` / `pm -l` 依赖它 |
| `core.SolutionFile`（新增） | 仓库内 `<name>.pmsln` | 解决方案成员关系、配置、启动项目、依赖；**可共享的真相源** |

- `.pmsln` 管成员关系；`solution.json` 仍保存最近 / 活动项目。
- `pm sln ...` 子命令直接读取 `.pmsln`，不依赖全局注册表。
- 可选：`pm sln open` 时把成员注册进全局并设置活动项目，方便随后使用 `pm -l` / `pm -cfg`。

## 3. 文件格式（schema 1）

`<name>.pmsln`，JSON（UTF-8、2 空格缩进，便于 diff）：

```json
{
  "schema": 1,
  "name": "my_workspace",
  "projects": [
    { "name": "core", "path": "libs/core" },
    { "name": "app",  "path": "apps/app" },
    { "name": "cli",  "path": "tools/cli" }
  ],
  "startup_project": "app",
  "configurations": {
    "debug":   { "build_mode": "debug" },
    "release": { "build_mode": "release" }
  },
  "dependencies": {
    "app": ["core"],
    "cli": ["core"]
  }
}
```

字段：

| 字段 | 必填 | 说明 |
|---|---|---|
| `schema` | 是 | 格式版本，当前 `1`；未知版本报错 |
| `name` | 是 | 解决方案名（仅展示） |
| `projects` | 是 | 成员列表，至少 1 项 |
| `projects[].name` | 否 | 成员在解决方案内的别名；缺省取项目配置里的 `name`；**唯一** |
| `projects[].path` | 是 | 相对 `.pmsln` 所在目录（也接受绝对路径）；解析后校验目录存在且含 `.pmconfig/config.json` 或 `go.mod` |
| `startup_project` | 否 | 默认运行/启动的成员名；缺省取第一个成员 |
| `configurations` | 否 | 配置名 → `build_mode`（`debug` / `release`）；缺省提供 `debug` / `release` 两个映射 |
| `dependencies` | 否 | 项目名 → 所依赖的成员名列表；用于拓扑构建顺序（S2 起用于头文件/库注入） |

校验规则（读取 / 修改时报错并列出原因）：
- `schema` 不支持、`name` / `projects` 缺失、成员名重复；
- 成员路径不存在或不是 pm 项目（无 `.pmconfig/config.json` 且无 `go.mod`）；
- `startup_project` / `dependencies` 引用了未知成员；
- 依赖出现环（报错时打印环路径，如 `app -> core -> app`）。

## 4. CLI 设计

```text
pm sln init <name> [dir]                  # 创建 <name>.pmsln（dir 默认当前目录）
pm sln add <project-path> [--name x] [--startup]
pm sln remove <name>
pm sln list [-f file]                     # 成员、依赖、启动项目、配置
pm sln build [project] [-f file] [--config debug|release] [--platform <os>-<arch>] [-r]
pm sln clean [project] [-f file]
pm sln run [project] [-f file] [--config ...] [-- args...]
pm sln tui [file]                         # 独立解决方案 TUI（别名 pm sln open；不触碰单项目注册表/TUI）
```

- **自动发现**：执行 `pm sln <cmd>` 时从当前目录向上查找 `*.pmsln`（同目录多个时要求 `-f` 指定）；`-f/--solution` 显式指定文件。
- `pm sln add`：按 `pm load` 同样的方式解析项目并取项目名，写入相对路径。
- `pm sln remove`：只移除成员声明，不动磁盘文件；若移除的是启动项目则回退至第一个成员。
- `pm sln build`：
  - 不指定 `project` → 按拓扑序构建全部成员；
  - 指定 `project` → 构建该成员及其全部依赖；
  - `--config` 选择解决方案配置，映射为各项目的 `build_mode` **内存覆盖**（不写回各项目的 `config.json`）；
  - `-r` 透传为 rebuild；`--platform` 透传到每个成员的构建（见 `windows.md` / `platform.md`）；
  - 按序执行，失败即中止并指明失败成员；后续可按依赖分层并行。
- `pm sln run`：默认运行 `startup_project`；`-- args` 透传（建议仅本次生效，不写回项目配置）。
- `pm sln clean`：按依赖逆序清理，或只清理指定成员。
- 单项目命令保持原样；在含 `.pmsln` 的目录中运行 `pm build` 等仍按单项目语义（活动项目 / 名称解析）。

## 5. 构建语义与项目引用

### 5.1 构建顺序（S1/S2）

- 拓扑排序 `dependencies`；同级按 `projects` 声明顺序；检测到环时报错并打印环路径（如 `app -> core -> app`）。
- 每个成员独立调用 `Project.BuildWithWriter`（现有实现不依赖全局 cwd，可安全顺序/并发执行）；
  `BuildMode` 使用配置覆盖值。

### 5.2 项目引用自动链接（S3）

- 当 `app` 依赖 `core` 且 `core` 为库项目（`generate_type: static_lib` / `share_lib`）：
  - 构建 `app` 时在 CMake 生成中注入（仅构建期合并，不写回 `app` 的 `config.json`）：
    - 头文件目录：`<core>/inc`（及 core 配置的 `include_dirs`）；
    - 库目录与库名：`<core>/output/<mode>/lib` + 目标名（`libcore.a` / `core.lib` / `libcore.so`）。
  - 生成器增加可选入参：`GenerateCMakeListsWithRefs(cfg, dirInfo, refs)`，`refs` 由解决方案解析，不改动 `ProjectConfig`。
- Go 项目引用：一期不支持自动注入，可用 `go.work` 或成员间 `replace`（后续）。

## 6. core 数据结构与 API

```go
// go/core/solution_file.go
type SolutionFile struct {
    Path           string
    Schema         int
    Name           string
    Projects       []SolutionMember
    StartupProject string
    Configurations map[string]SolutionConfig
    Dependencies   map[string][]string
}
type SolutionMember struct {
    Name string `json:"name,omitempty"`
    Path string `json:"path"`
}
type SolutionConfig struct {
    BuildMode BuildMode `json:"build_mode"`
}

func LoadSolutionFile(path string) (*SolutionFile, error)
func (s *SolutionFile) Save() error
func (s *SolutionFile) ResolvePath(memberName string) (string, error) // 绝对路径
func (s *SolutionFile) Validate() error
func (s *SolutionFile) BuildOrder() ([]string, error)                  // 拓扑序 / 环报错
func (s *SolutionFile) BuildModeFor(project, config string) BuildMode
```

- 路径解析：`filepath.Abs(filepath.Join(filepath.Dir(s.Path), member.Path))`；
  保存时尽量写相对路径（`filepath.Rel`）并统一 `/` 分隔符（`filepath.ToSlash`）。
- 读取时容忍未知字段（向前兼容）；写回保留 schema 已知字段。

## 7. 与多语言 / 多平台的组合

- 成员可以是 C++ 项目（`build_system: cmake`）或 Go 项目（`build_system: go`）；
  `pm sln build` 按每个成员的 `build_system` 分派，不需要解决方案感知语言。
- `--platform windows-amd64`：透传到每个成员（C++ 走交叉工具链，Go 走 `GOOS/GOARCH`）。
- `configurations` 目前只映射 `build_mode`；未来可扩展每个配置映射更多字段（如 `platform`），保持向前兼容。

## 8. 代码改动点

| 文件 | 改动 |
|---|---|
| `go/core/solution_file.go`（新） | 结构、读写、校验、路径解析、拓扑排序、配置映射 |
| `go/cmd/cli.go` / `go/cmd/main.go` | `sln` 子命令组；`printHelp` 增加说明 |
| `go/core/cmake.go` | `GenerateCMakeListsWithRefs`（S3） |
| `go/tui/tui.go` | 可选：`sln open` 注册成员、项目列表显示解决方案成员标记 |
| 测试 | 读写 roundtrip、校验错误、拓扑/环、`sln build` 两项目顺序集成测试 |

## 9. 分阶段与验收

1. **S1（1~2 天）**：格式 + 校验 + 读写 + `pm sln init/add/remove/list`（路径解析、自动发现）。
   验收：多项目 `.pmsln` 可增删成员并 `pm sln list` 显示。
2. **S2（1~2 天）**：`pm sln build/clean/run`：拓扑构建、配置覆盖、`--platform` / `-r` 透传。
   验收：`core`(lib) + `app`(exe) + 一个 Go 项目，`pm sln build` 按序完成，`pm sln run` 运行启动项目。
3. **S3（1~3 天，可后置）**：项目引用头文件/库自动注入；TUI 视图 / `sln open`；按依赖分层并行构建。

## 10. 风险与未决

1. 类型命名与现有 `core.Solution` 易混：文档统一称“解决方案文件”，代码用 `SolutionFile`（避免改动现有 40+ 处引用）。
2. 依赖注入时库名/目标名与各平台库后缀（`.a` / `.lib` / `.so` / `.dylib`）匹配，需复用 `LibraryFiles` 逻辑。
3. `pm sln run -- args` 是否写回项目 `run_args`：建议仅本次生效。
4. 同目录多个 `.pmsln` 或向上发现冲突时强制 `-f`。
5. 是否未来导入 VS `.sln`：不做；若需要另开设计。
6. 多层嵌套解决方案不支持：向上找到第一个即停。
