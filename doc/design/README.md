# 设计稿（未实现）

本目录下都是**尚未实现**的设计文档，代码里没有对应功能。放在这里是为了和
[已实现的参考文档](../package.md)区分开——阅读时请勿当作待办计划。

| 文档 | 主题 | 状态 |
|---|---|---|
| [registry.md](registry.md) | 远端共享仓库：HTTP 协议、`index.json` 索引、上传/下载/鉴权、客户端缓存 | 暂缓实施 |
| [platform.md](platform.md) | 平台（OS / 架构）维度：`<os>-<arch>` 标识、包内 `lib/<platform>/` 布局、安装回退规则 | 阶段 1/2 已实现；阶段 3 未实现 |
| [windows.md](windows.md) | Windows 支持：pm 在 Windows 本机运行构建 + Linux 交叉编译 `windows-amd64` 目标（命令执行、钩子、CMake、工具链、包与内置包） | W1/W2 已实现；W3 部分实现 |
| [go-projects.md](go-projects.md) | Go 项目支持：`build_system: "go"`、`go build` 分派、init 模板与 TUI 适配；依赖交给 go 工具链 | 已实现 |
| [sln.md](sln.md) | 自有解决方案文件 `.pmsln`：成员、配置映射、启动项目、项目依赖与构建顺序 | S1/S2 已实现；S3 部分实现（独立 TUI 已完成） |

当前实际行为：

- 只使用**本地**仓库 `~/.project_manager/repo/`，没有远端存储；
- 包只对应**构建它的那台机器**，配置里没有 OS / 架构维度；
- 构建命令已不依赖 shell（直接调用 cmake）；构建钩子 Unix 用 `.sh`，Windows 可用 `.bat/.cmd/.ps1`（W1）；
- 项目侧与包侧均已支持平台维度（`platforms` / `target_platform` / `toolchains` / `--platform`、MinGW-w64 工具链、`manifest.platforms` / `lib/<platform>/<mode>` 安装回退）；内置包多平台预编译产物（W3 剩余部分）尚未完成；
- 支持 C++（CMake）与 Go（`build_system: "go"`）项目；多项目可用 `.pmsln` 解决方案文件（`pm sln ...`）共享成员关系/依赖/构建顺序，全局注册表仍在 `~/.project_manager/solution.json`。

## 建议实施顺序

三份新设计（`windows.md` / `go-projects.md` / `sln.md`）共享若干前置重构
（`core/platform.go` 平台维度、命令执行去 shell 化 `runArgv`、`build_system` 分派），建议按下列顺序落地：

1. **windows.md W1**：Windows 本机运行可用（2~4 人日）——**已完成**
2. **windows.md W2 + platform.md 阶段 2**：平台维度 + Linux 交叉编译 `windows-amd64`（2~3 人日）——**已完成**
3. **go-projects.md G1/G2**：Go 项目构建与 TUI 适配（3 人日）——**已完成**
4. **sln.md S1/S2**：`.pmsln` 解决方案与拓扑构建（2~4 人日）——**已完成**
5. 收尾 / 可选：windows.md W3（包侧已完成，内置 Windows 预编译包待补）、sln.md S3（独立 TUI 已完成；项目引用自动注入、并行构建待补）

每份文档内都有分阶段验收标准与测试矩阵。

已实现的内容见 [usage.md](../../usage.md)、[../package.md](../package.md)、[../config.md](../config.md)。
