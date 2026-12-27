# 本机自定义规则与环境（`.agents/local/`）

本目录用于存放**仅限当前机器使用、不提交到 Git** 的补充信息与个人偏好，供所有读取 `AGENTS.md` 的 AI Agent 按需查阅。

## 目录结构

```text
.agents/local/
├── README.md        # 本说明（随仓库跟踪）
├── .gitkeep         # 目录占位（随仓库跟踪）
├── environment.md   # 本机工具路径、远端部署目标与安全凭据引用方式（gitignored）
└── preferences.md   # 可选：个人开发习惯或额外规则补充（gitignored）
```

> 若希望某类高频无敏感偏好由特定 Harness 自动强注入，也可使用同样已被 `.gitignore` 忽略的仓库根 `AGENTS.override.md`（Codex）或 `.agents/rules/*.local.md`（Antigravity）。

## 安全边界

- **禁止写入明文密码、API Key、Cookie、私钥或私站原始 HTML**；即使文件已被 `.gitignore` 忽略，也不应存明文凭据（可仅记录加密凭据路径或 `SSH_ASKPASS` / SSH 密钥别名等调用方式）。
- 不得把本目录内本地信息或凭据路径细节外泄到提交信息、公开文档或远端请求中。
