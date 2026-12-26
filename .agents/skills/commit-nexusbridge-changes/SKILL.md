---
name: commit-nexusbridge-changes
description: 约束 NexusBridge 仓库的 Git 暂存与提交工作流，并根据实际差异生成中文 Conventional Commit 信息。用户要求提交、commit、暂存后提交、准备发布提交或修改提交信息时使用；不授权 push、tag、release 或 amend。
---

# NexusBridge Git 提交

## 提交信息

使用以下格式：

```text
type(scope): 中文摘要
```

- 保留英文提交 `type`：`feat`、`fix`、`refactor`、`docs`、`test`、`build`、`ci`、`chore`、`perf`、`style`、`release`。
- 发布提交固定使用 `release: <版本号>`，例如 `release: v0.4.0-beta`；不要添加“准备”等词，不要使用 `chore(release)`，也不要为 `release` 添加 scope。
- `scope` 可选，使用仓库已有的简短英文领域名，如 `series`、`webui`、`cover`、`site`、`qbittorrent`；修改横跨多个领域时省略。
- 冒号后的摘要必须使用中文。专有名词如 MKV、WebUI、SQLite、qBittorrent 可以保留原文。
- 从实际暂存差异总结主要用户价值或修复结果，不照抄用户指令，不罗列文件名。
- 摘要保持单句、简洁、无句号。一个提交只表达一个逻辑主题。
- 需要正文时使用中文说明原因、行为边界或迁移影响；不要复述摘要。

仓库历史风格参考：

```text
feat(series): 添加剧集序号自动识别
fix(series): 修复剧集识别问题
feat(cover): 添加种子封面持久缓存并优化图片下载
release: v0.4.0-beta
```

不要生成英文摘要，例如 `feat: add persistent subtitle management`。

## 工作流

1. 查看当前分支、`git status --short`、已跟踪和未跟踪差异以及近期提交风格。
2. 区分本次任务修改与工作区其他无关改动：
   - 范围清晰时直接继续，仅暂存本次提交对应的显式文件列表（`git add -- file1 file2`），不要用 `git add .` 或 `git add -A` 混入无关修改。
   - 若存在边界不清或同一文件内互相重叠的无关改动，先向用户说明并确认纳入范围，不擅自纳入、丢弃或改写。
3. 运行必要检查并核对文档同步：
   - 按改动范围执行对应本地测试（如 `python scripts/test.py go` / `build` / `web` / `qb`）。
   - 对照根目录 `AGENTS.md` 的文档触发矩阵检查拟提交文件：若改动涉及 `internal/server/`、`internal/storage/schema.go`、`internal/config/`、`webui/src/router.ts`、`docker/` 或增删核心入口文件，确认已同步对应真源文档并运行 `python scripts/check_docs.py`。
4. 暂存后审查暂存区：
   - `git diff --cached --check`
   - `git diff --cached --stat`
   - 核对 `git status --short`，确认没有多余文件被暂存。
   - 检查暂存差异，确认不包含真实 Cookie、密码、Token、API Key、Authorization 或私钥。
5. 发现真实凭据、意外文件、空提交或检查失败时停止，不创建提交。
6. 使用规范的中文提交信息执行本地 `git commit`，完成后报告提交哈希、提交主题、已执行的检查以及工作区剩余未提交文件。若本次提交收尾了 `.agents/tasks/active/` 中对应的跨会话任务，顺手将其归档至 `.agents/tasks/archive/`（两者默认 gitignored，见 [.agents/tasks/README.md](../../tasks/README.md)）。

## 边界

- 用户要求提交时，可直接完成本地暂存与提交；仅在改动归属不清或存在异常时暂停确认。
- 除非用户明确要求，不执行 `git push`、创建/推送 tag、GitHub Release、工作流触发或 `git commit --amend`。
- 禁止用 `reset`、`checkout`、`clean` 等命令清除用户未提交的内容。
