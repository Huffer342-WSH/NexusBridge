# 日常开发流程

本文定义 NexusBridge 的本地开发与验证闭环。核心目标是让开发者与 AI agent 用最短反馈回路交付可靠改动，同时保持文档与代码一致。

## 开发闭环

1. **明确目标与上下文**
   - 用可观察的行为描述完成条件；排查故障时先确认复现路径和现状。
   - 先执行 `git status -sb` 了解工作区现状，并检查 `.agents/tasks/active/` 是否有正在推进的关联任务（有则先阅读，避免重复调研或违背既有决策）。
   - 按 `AGENTS.md` 中的文档导航，只加载与本次任务直接相关的架构、模块或契约文档。
2. **定位并做最小完整实现**
   - 跨端变更沿 `WebUI → HTTP API / OpenAPI → internal/core → storage / 基础设施` 逐层核对。
   - 界面变更遵循 [WebUI 美术风格](../ui-style.md) 与 [前端路由状态](../frontend.md)。
3. **编写高价值测试并本地自证**
   - 随代码改动直接补充或更新有价值的回归、契约或集成测试（无需事前审批），质量标准见 [测试说明](../testing.md#编写高价值测试)。
   - 按下表运行对应本地测试组，确保改动在本地闭环验证通过。
4. **同步受影响的真源文档并校验**
   - 对照根目录 [AGENTS.md](../../AGENTS.md#文档自动维护代码改真源同步改) 的触发矩阵，直接更新对应唯一真源文档（只改不变量、契约、配置或入口，不复述实现、不在多处重复；删除旧功能时同步删旧文档段落）。
   - 运行 `python scripts/check_docs.py`，确保路由、OpenAPI、SQLite 表与版本、前端路由、代码路径和 Markdown 链接全部一致。
5. **简洁交付与跨会话交接**
   - 说明核心改动、实际执行的验证命令与结果，以及未覆盖的边界（例如未连真实 PT 站点或未部署远端）。
   - 对多步骤/未完结任务，原地更新 `.agents/tasks/active/<slug>.md`（已完成、下一步、关键决策与阻塞点）；任务完成后移至 `.agents/tasks/archive/`。规范见 [.agents/tasks/README.md](../../.agents/tasks/README.md)。

## 本地检查选择

优先使用仓库根目录的统一入口 `python scripts/test.py`；所有测试数据、临时数据库、双 qB 实例和报告都隔离在仓库内，可直接自主执行。

| 修改范围 | 推荐检查 |
| --- | --- |
| Go 业务逻辑 / 存储 / 解析 / API | 先跑定向 `go test ./tests -run ^TestName$ -count=1`，再跑 `python scripts/test.py go` |
| WebUI 类型检查与生产构建 | `pnpm --dir webui run build` |
| 页面交互或路由 | `python scripts/test.py web` 自动构建并运行真实后端、隔离双 qB 和 Playwright。需本机 qB、FFmpeg 和浏览器，见[测试说明](../testing.md#在工程根目录运行)。 |
| qB 交互 / 文件管理 / 恢复 / 前后端全链路 | `python scripts/test.py qb`（自动执行前端构建 + 本地隔离双 qB + 真实后端 + 无模拟 API 浏览器测试） |
| 跨模块大改动或发版前验证 | `python scripts/test.py all` |
| 仅文档 | `python scripts/check_docs.py` 与 `git diff --check` |

需要手工联调时，启动后端 `go run ./cmd/nexusbridge serve`（默认 `:8090`）与前端 `pnpm --dir webui run dev`（默认 `http://127.0.0.1:5173`，`/api` 代理至 `:8090`）。不要把本地页面的结果当作远端部署验证结果。

## 浏览器与部署验证

- **本地实例**：可使用 Playwright 或浏览器工具自由操作、复现交互并核对控件、网络请求与界面状态。
- **远端 / 生产实例**：仅在用户明确要求查看线上页面或执行部署验证时访问。部署流程见 [ARM64 容器部署](arm64.md)。涉及线上真实站点、生产 qB 任务或真实磁盘文件的写入/删除操作前，确认影响范围。
- **输出脱敏**：报告、日志摘录和截图中不暴露 Cookie、密码、API Key、私人媒体敏感路径或原始私站 HTML。
