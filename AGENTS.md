# AGENTS.md

NexusBridge 是跨平台媒体管理器（Go 1.26.1 + Vue 3 / TypeScript / Naive UI + SQLite WAL + Wails v3）。Desktop 桌面端与 WebUI/CLI 服务版共用同一套 `internal/core` 业务层、SQLite 存储与 Vue WebUI。

## 工作原则

- **本地开发闭环默认自主完成**：阅读代码、修改实现、编写或更新测试、运行本地检查（包括隔离双 qB 与 Playwright 端到端测试）以及同步受影响的文档，均无需事前审批。
- **仅对真实外部副作用设边界**：部署远端容器、修改线上/生产真实数据、`git push`、创建 tag/Release、或丢弃用户未提交的无关改动，只在用户明确要求时执行。
- **保留现有工作区状态**：动手前先查看 `git status -sb`，尊重用户已有的未提交修改。
- **移动与重命名**：移动或重命名 Git 已跟踪的文件或目录时，先用 `git mv -- <原路径> <新路径>`，再修改内容和引用。不要直接改名或先删后建。`git mv` 会暂存路径变化，完成后用 `git diff --cached --summary` 核对。
- **本机自定义注入**：如存在已忽略的 `.agents/local/*.md`（见 [.agents/local/README.md](.agents/local/README.md)），涉及本机工具链、个人偏好或远端目标时按需查阅；禁止在其中保存明文密码、Cookie 或私钥，也不得把本地信息带入提交。

## 跨会话协作（自动生效）

- **何时启用**：多步骤开发、功能规划/设计提案、代码评审待办清单、跨会话推进、中途暂停/阻塞或准备交接给新会话时，统一写入 `.agents/tasks/active/<slug>.md`（单轮小改动或纯问答无需建档）。未上线的功能设计提案与规划默认放此处，不要直接新增到 `docs/development/`；只有用户明确要求随仓库/社区协作共享的长期 RFC 或 Roadmap 才写入 `docs/`。
- **开场自动接手**：开始开发任务前，先检查 `.agents/tasks/active/`；若存在关联任务文件，先读取再动手，避免重复调研或违背既有决策。存在多个无关活跃任务且用户未指明时，先简短确认。
- **过程自主更新**：在关键里程碑、暂停、阻塞或会话结束前，直接原地覆盖更新任务文件（无需审批），保持 30–80 行精炼现状，固定包含：`目标与完成标准`、`已完成`（含改动文件与验证结果）、`下一步`（具体到文件/接口/测试）、`关键决策与注意事项`。完整模板见 [.agents/tasks/README.md](.agents/tasks/README.md)。
- **完成自动归档**：验收完成后将文件移至 `.agents/tasks/archive/`，并将稳定变更同步到 `docs/`。`active/` 与 `archive/` 默认 gitignored，不污染 Git 提交历史。

## 架构铁律

- **单向分层**：`cmd`/`cli`/`server`/`desktop` → `internal/core` → 基础设施包（`storage`、`parser`、`fetcher`、`requestpolicy`、`qbittorrent`、`config`、`network`、`mihomo`、`logging`）。适配层保持薄，不复制业务编排；基础设施包不得反向依赖 `core`。
- **存储边界**：业务事实存主库 `nexusbridge.db`，可重建索引存 `nexusbridge.index.db`，原始种子与缓存文件落盘（`torrents/`、`covers/`、`thumbnails/`、`subtitles/`）；qB 实时运行态（进度、速度、状态、ETA 等）只留内存，不写入 SQLite。
- **安全与隔离**：不提交真实 Cookie、账号密码、API Key、私钥或真实私站 HTML 响应；所有站点请求统一经 `requestpolicy` 与 `internal/core/site_requests.go`；自动化测试数据与临时产物留在仓库内（`tests/output/`、`dist/test-tools/`）。
- **代码约定**：Go 代码使用符合 GoDoc 规范的中文注释；WebUI 遵循 `docs/ui-style.md`（Naive UI + `@lucide/vue`）。

## 文档自动维护（代码改、真源同步改）

修改代码时按以下触发矩阵直接同步对应**唯一真源（SSOT）**，并在完成后运行 `python scripts/check_docs.py` 验证零漂移：

| 修改的代码区域 | 同步维护的真源文档 |
| --- | --- |
| `internal/server/*`（路由 / 请求响应 / 状态码） | `docs/api/openapi.yaml`、`docs/api.md`、`webui/src/api.ts`、`webui/src/types.ts` |
| `internal/storage/schema.go`、`sqlite.go`（表 / 索引 / 版本 / 落盘目录） | `docs/storage.md` |
| `internal/config/config.go`、`internal/runtimeconfig/*`（配置 / 默认值 / 环境变量） | `docs/config.md` |
| `webui/src/router.ts`（页面路由 / URL 或 `localStorage` 状态边界） | `docs/frontend.md` |
| `internal/core/*`（模块不变量、边界变化或新增/删除关键入口文件） | 对应 `docs/modules/<domain>.md`；入口文件变化时同步 `docs/architecture.md` |
| `docker/Dockerfile`、`docker/compose.yaml`（端口 / 卷 / 服务 / 依赖） | `docker/README.md` |
| `scripts/test.py`、CI workflow（测试入口 / 本地打包流程） | `docs/testing.md` |

**防膨胀准则**：`docs/` 只维护**已上线系统的唯一真源**（不变量、边界、契约、设计取舍与代码入口）与长期开发手册，不复述代码实现细节、不枚举具体 `Test*` 函数名、不在多份文档重复同一事实（其余文档只留链接）；未落地的单功能提案与规划默认放 `.agents/tasks/active/`，删除或替换旧能力时必须同步清理旧文档段落。

## 测试准则（免审批、重实效）

- **直接编写和更新测试**：新增或改写测试用例无需等待用户批准，随功能与修复一起提交验证。
- **确保测试足够有用**：
  - 断言可观察的外部行为、状态转换、契约或持久结果，而非脆弱的私有实现细节。
  - 每个测试都应具备真实的回归拦截能力（破坏被测逻辑时应稳定失败），不写复读实现的 mock 断言、无断言占位或纯凑覆盖率的测试。
  - 优先使用本地真实依赖（临时 SQLite、回环 HTTP、本地 Playwright、项目内隔离双 qB）；仅在隔离外部不可控因素（PT 站点、可控时钟、故障注入）时使用 fake/stub。
- **如实区分验证边界**：离线/fake 测试验证逻辑与契约，`python scripts/test.py qb` 验证本机真实双 qB 与无模拟 API 的全链路；不把 fake 结果表述为真实 PT 站点或生产 qB 的验证。

详细规范与环境说明见 [测试说明](docs/testing.md)。

## 快速反馈命令

```bash
# 本机全量检查（go -> build -> qb，浏览器只运行一轮）
python scripts/test.py all

# 按改动范围分组运行
python scripts/test.py go      # 站点、Cookie、分页和 SQLite 回归
python scripts/test.py build   # WebUI 类型检查与生产构建、Go 正式版编译
python scripts/test.py web     # 构建 + 真实后端、隔离双 qB 与 Playwright
python scripts/test.py qb      # 包含 web，另验删除保护、恢复与视频归属

# 文档一致性检查（路由/OpenAPI/Schema/前端路由/代码路径/链接，<1 秒）
python scripts/check_docs.py

# 常用快速定向检查
go test ./...
go test ./tests -run ^TestName$ -count=1
pnpm --dir webui run build
pnpm --dir webui run format:check
git diff --check

# 本地开发服务（后端 :8090，Vite :5173 并将 /api 代理到 :8090）
go run ./cmd/nexusbridge serve
pnpm --dir webui run dev
```

## 文档与技能导航（按需加载）

根据当前任务只读取相关文档，避免无谓消耗上下文：

| 任务场景 | 文档 / 技能 |
| --- | --- |
| 日常开发流程与验证方式 | [docs/development/workflow.md](docs/development/workflow.md) |
| 系统架构、分层约束与代码入口 | [docs/architecture.md](docs/architecture.md) |
| HTTP API 契约（机器可读真源）与速查 | [docs/api/openapi.yaml](docs/api/openapi.yaml)、[docs/api.md](docs/api.md) |
| 数据库表结构、WAL 策略与文件布局 | [docs/storage.md](docs/storage.md) |
| 运行配置、路径优先级与默认值 | [docs/config.md](docs/config.md) |
| 前端路由、状态边界与 UI 风格约束 | [docs/frontend.md](docs/frontend.md)、[docs/ui-style.md](docs/ui-style.md) |
| 测试体系、高价值测试标准与本地 CI (`act`) | [docs/testing.md](docs/testing.md) |
| 业务模块细节 | [site](docs/modules/site.md)、[media-filtering](docs/modules/media-filtering.md)、[media-library](docs/modules/media-library.md)、[playback](docs/modules/playback.md)、[subtitles](docs/modules/subtitles.md)、[recovery](docs/modules/recovery.md) |
| 代码 Review（仅执行 Review 时加载） | [docs/review.md](docs/review.md) |
| ARM64 容器部署（仅要求部署验证时加载） | [docs/development/arm64.md](docs/development/arm64.md) |
| Git 暂存与中文 Conventional Commit | [.agents/skills/commit-nexusbridge-changes/SKILL.md](.agents/skills/commit-nexusbridge-changes/SKILL.md) |
| 跨会话任务交接规范与模板 | [.agents/tasks/README.md](.agents/tasks/README.md) |
