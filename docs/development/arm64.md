# Windows 开发机部署到 Linux ARM64 容器

适用于使用仓库 [Dockerfile](../../docker/Dockerfile) 和 s6-overlay 的一体化容器。只更新 NexusBridge 程序。镜像依赖、启动脚本或系统工具发生变化时，需要单独规划镜像更新。容器重建会丢失写入容器可写层的程序。

## 1. 本地构建

从仓库根目录启动独立 PowerShell 会话。检查 `go version`，工具路径和远端目标从本地 `.agents/local/environment.md`（若存在）或用户给出的环境信息获取。不要将目标架构写入全局 Go 配置。

生产构建将 `webui/dist` 嵌入程序。前端有变化、切换分支或现有产物来源不明时，先构建前端。仅后端变化且确认前端产物匹配时可复用。

```powershell
pnpm --dir webui run build
if ($LASTEXITCODE -ne 0) { throw "WebUI 构建失败" }
```

如果 pnpm 提示要清理依赖目录，先核对 `webui/package.json` 声明的 pnpm 版本。已有依赖完整且与锁文件匹配时，可在 `webui` 下依次执行 `.\node_modules\.bin\vue-tsc.cmd --noEmit` 和 `.\node_modules\.bin\vite.cmd build`，任一步失败即停止。

```powershell
$env:GOOS = "linux"
$env:GOARCH = "arm64"
$env:CGO_ENABLED = "0"
go build -tags production -trimpath -buildvcs=false -ldflags="-s -w" -o dist/arm64/nexusbridge ./cmd/nexusbridge
if ($LASTEXITCODE -ne 0) { throw "ARM64 构建失败" }
go version -m dist/arm64/nexusbridge
Get-FileHash dist/arm64/nexusbridge -Algorithm SHA256
```

确认输出包含 `linux`、`arm64`、`CGO_ENABLED=0` 和 `production`。完成后关闭该会话（或清理环境变量）再运行 Windows 本地测试。

## 2. 部署前检查

- 通过 SSH 确认目标主机、架构、容器名、镜像、挂载和可写空间。确认 `/app/nexusbridge` 可被原子替换，并记录当前文件摘要、属主及权限。
- 在容器内用 `s6-svstat /run/service/svc-nexusbridge` 检查进程，记录 PID。检查 `/api/health` 和目标页面的原始状态。若服务已有异常，先查明原因。
- 核对有无正在进行的恢复、扫描、播放等受重启影响的工作。涉及不兼容的数据库迁移或配置变更时，先制定并确认一致性备份与恢复方案，不能只依赖旧程序回滚。

## 3. 仅替换 NexusBridge

1. 通过 SSH 传输产物，使用 `docker cp` 或等效方式放入容器 `/app` 下的唯一临时文件。校验容器内 SHA-256 与本地一致，设置与原程序相同的属主和执行权限。失败时停止，不触碰运行文件。
2. 在同一目录保留带唯一版本标识的旧程序副本，核对摘要。用同一文件系统内的 `mv` 将新文件原子替换到 `/app/nexusbridge`。禁止直接覆盖运行中的文件。
3. 在容器内执行 `s6-svc -r /run/service/svc-nexusbridge`。此操作会短暂中断 NexusBridge。保持容器、qBittorrent 和 Mihomo 运行，不覆盖 `/config`。
4. 确认新 PID 稳定，核对运行程序摘要与本地产物一致，再检查 `/api/health` 返回 `status=ok`。在浏览器中刷新目标页面，按 [日常开发流程](workflow.md) 验证本次改动。

## 4. 失败处理与交付

若新进程无法稳定启动或健康检查持续失败，先保留必要的脱敏日志。确认旧版兼容当前数据后，用已校验的备份原子恢复程序，再单独重启并复查 PID、摘要、健康接口和页面。若数据不兼容，停止反复重启并按事先确认的恢复方案处理。

清理本次上传的临时文件，保留可用的回滚副本。报告实际运行版本、备份位置、浏览器验证结果和未解决的问题。若只完成构建，明确说明远端未变更。
