# 测试说明

Go 应用场景测试位于 `tests/`，前端与端到端测试位于 `webui/tests/`。页面、种子、代理订阅和数据库均由工程内样例或测试程序提供。

## 编写高价值测试

新增或改写测试用例**无需事前审批**，但应遵循“宁缺毋滥、能抓真问题”的质量标准：

1. **测可观察行为与不变量，不测内部实现细节**：优先断言 HTTP 响应契约、领域状态转换、SQLite 持久化结果、文件落盘与错误语义，避免锁死内部函数拆分或调用次序。
2. **具备真实回归拦截力**：每个用例应有明确失效条件——如果把被测逻辑改错或删掉，测试必须稳定失败。修复 Bug 时优先补最小复现回归用例。
3. **优先用真实本地依赖**：优先使用临时目录、临时 SQLite、回环 HTTP 服务、本机 Playwright 与项目内隔离双 qB；仅在需要隔离外部不可控依赖（PT 站点页面、可控时钟、故障注入）时使用 fake/stub。
4. **优先收敛到现有场景**：能在现有真实流程中验证的故障，直接补关键断言。单独用例优先留给已发生的回归、数据损失、隐私泄露或必须独立复现的风险。
5. **诚实标明验证范围**：离线/fake 测试不能替代真实 qB 或真实 PT 站点验收；报告结果时区分本地离线、本地真实双 qB 与真实外部环境。

## 本地测试约束

所有自动化测试都应能在一台开发机上独立完成准备、运行、验证和清理。Windows 本机支持通过 PowerShell、Git Bash 或 Python 3 操作，Linux 和 CI 复用相同入口。远程 ARM64 部署仅用于额外的环境兼容性验证。测试用的配置、种子、下载文件、数据库、临时文件和报告全部留在工程目录，不读取生产配置或真实下载目录，可直接自主运行。

### 在工程根目录运行

```bash
python scripts/test.py all
```

文档一致性检查单独运行 `python scripts/check_docs.py`。它核对 HTTP 路由、OpenAPI、SQLite 表与版本、前端路由、代码路径和 Markdown 链接。`.agents/` 下只检查任务说明和技能文档，跳过本机任务记录。修改扫描范围后可运行 `python -B -m unittest discover -s tests -p test_check_docs.py` 验证边界。

开发机需要 Python 3.10+、Go 1.26.1+、Node.js 22.12+ 和 WebUI 锁文件对应的 pnpm 依赖。首次使用先准备 Go 模块和前端依赖。入口复用现有依赖，关闭测试期间的 Go 模块网络下载。Windows 可直接从 Git Bash 或 PowerShell 运行，无需 WSL、Docker 或 SSH。若 Go 不在 PATH，可在已忽略的 `tests/config.local.json` 中设置 `go` 字段，值为 `go` 可执行文件的绝对路径。

| 参数 | 运行范围 |
| --- | --- |
| `go` | 快速离线回归。用合成页面、回环 HTTP 和临时 SQLite 检查 KamePT 列表、置顶分页、Cookie 隔离和大批量 qB 关联 |
| `build` | WebUI 类型检查、生产打包和带 `production` 标签的本机 Go 服务版编译，结束后清理临时程序 |
| `web` | 先构建，再用 Playwright 连接真实 Go 后端和临时双 qB，验证文件选择与传输、任务管理与恢复预览、页面间同步、媒体库排序、封面代理、Mihomo 导入和视频播放 |
| `qb` | 包含 `web`，再覆盖物理删除与共享保护、保留文件后的本机恢复、按路径去重和封面回退 |
| `all`（默认） | 运行 `go`、`build` 和 `qb`。构建、双 qB 与浏览器各启动一轮 |

`web` 与 `qb` 共用同一套浏览器用例，均需本机 qB、支持 libx264 的 FFmpeg 和浏览器。`webui` 下的 `pnpm run test:e2e` 也调用 `web`。测试只向回环服务发送请求，项目外部的站点和图片服务用合成数据替代。

Windows 优先使用本机 Edge。缺少浏览器时，在仓库根目录用 Bash 执行 `PLAYWRIGHT_BROWSERS_PATH="$PWD/dist/test-tools/playwright" node webui/node_modules/@playwright/test/cli.js install chromium`，或复用本机已安装的 Playwright Chromium。Playwright 报告位于 `webui/playwright-report/live`。测试截图及错误上下文位于 `webui/test-results`。工具缓存位于 `dist/test-tools`。每组独立运行于 `tests/output/run-*`，退出时清理本次临时目录。

### 脚本与隔离

- 测试环境的启动、重置、执行和清理优先使用 Python 3 标准库或 Bash。复杂的进程、端口、路径和生命周期管理优先使用 Python，简单命令可使用 Bash。保留 Go 和 Playwright 原生测试入口。
- 手工验证用的临时 Go 程序可放在 `tests/output/_scratch/` 等以下划线开头的目录，验证后清理。`go test ./...` 会跳过这类目录，但不会按 `.gitignore` 排除包。
- 不把 PowerShell、SSH、特定盘符或固定局域网地址作为唯一运行方式。使用相对路径或运行时创建的临时目录，处理含空格的路径。运行前检查依赖并明确报错。
- 测试的做种端和下载端使用 `scripts/local_qb.py` 生成的临时配置，默认关闭桌面通知、添加种子提示和邮件通知。终端仍显示运行结果，不修改日常 qB 或系统通知偏好。
- qB 测试使用独立配置、数据库、下载路径和端口，不读取生产配置，不挂载真实下载目录。仅允许测试端之间传输，禁用外部发现和公网 tracker。复用本地安装的可执行文件时也必须使用独立实例。
- 成功、失败或中断后只清理本次创建的进程和临时资源。缺少依赖时明确报告缺项，不自动切换到线上实例或 fake。
- 全量运行列出各组通过、失败和跳过数量；必需的测试组未执行或存在跳过时，不报告通过。

### 本机 qBittorrent 集成环境准备

```bash
python scripts/test.py qb
# 也可显式指定本机程序，切勿传入日常使用的 WebUI 地址
python scripts/test.py qb --qb "/path/to/qbittorrent.exe"
```

- Windows 可从 [qBittorrent 官网](https://www.qbittorrent.org/download) 下载发行包，仅提取 `qbittorrent.exe` 到 `dist/test-tools/qb-5.3.2/`（或加入 `PATH`）；Linux 使用 `qbittorrent-nox`。运行器不会自行下载安装程序。
- `scripts/local_qb.py` 自动为双实例分配独立 `--profile`、临时口令、回环端口和下载目录，并预检空任务列表、回环绑定、禁用 DHT/PeX/LSD/端口转发；任一项不符立即退出。
- 仅清理本次生成并按哈希核实的测试任务（移除任务一律使用 `deleteFiles=false`）；物理删除用例只作用于本次在仓库内生成的临时文件。
- 所有本地套件均不连接真实 PT 站点或生产 qB。

## 本地 GitHub Actions 打包

Windows 上的 Docker Desktop 使用 Linux 容器模式时，可通过 `act` 运行 `build-release.yml` 的 Linux job。先运行 dry-run 检查 workflow 选择和 runner 映射：

```powershell
.\scripts\ci\run-act.ps1 -Job linux-arm64 -DryRun
```

完整执行 ARM64 打包：

```powershell
.\scripts\ci\run-act.ps1 -Job linux-arm64
```

默认产物为 `dist/nexusbridge-webui-linux-aarch64.tar.gz` 和 `dist/nexusbridge-desktop-linux-aarch64.tar.gz`。本地 `act` 跳过 GitHub artifact 上传，压缩包直接保留在 `dist/`。首次执行需要构建 ARM64 runner 镜像并下载 Actions，QEMU 仿真下的 Wails/Go 编译可能比原生 ARM64 runner 慢很多。

正式运行 ARM64 job 前，脚本会执行 `docker run --rm --platform linux/arm64 ubuntu:24.04 uname -m`，预期输出为 `aarch64`。如果基础镜像也出现 `exec format error`，说明 Docker Desktop 当前的 ARM64 模拟环境不可用，并非 Go 编译错误；重启 Docker Desktop、确认使用 Linux 容器模式后再次执行该检查。如果基础镜像正常而本地 runner 异常，使用 `-RebuildRunner` 重建 runner 镜像。

如果需要使用主机 `7890` HTTP 代理，显式传入容器可访问的地址：

```powershell
.\scripts\ci\run-act.ps1 -Job linux-arm64 -ProxyUrl http://host.docker.internal:7890
```

默认指令不会绕过 PowerShell 执行策略。如果 `.ps1` 被策略拦截，先确认脚本可信，再使用当前用户的 `RemoteSigned` 策略，或仅对单次命令显式使用 `-ExecutionPolicy Bypass`。

`build-release.yml` 是构建入口，`publish-release.yml` 是构建成功后调用的独立发布 workflow。`act` 固定传入 `publish_release=false`，因此本地打包不会创建 tag 或 GitHub Release。正式推送 `v*` tag 会全量构建并发布；手动发布必须选择 `all` 和 `publish_release=true`，空 `release_tag` 会生成 `manual-YYYY.MM.DD.<run_number>` prerelease tag。

修改 CI 后至少执行以下静态检查（不创建远程 tag 或 Release）：

```sh
bash -n scripts/ci/build-release-linux.sh
git diff --check
```

```powershell
$errors = $null
[System.Management.Automation.Language.Parser]::ParseFile(
  (Resolve-Path .\scripts\ci\build-release-windows.ps1),
  [ref]$null,
  [ref]$errors
) | Out-Null
if ($errors.Count -gt 0) { $errors | ForEach-Object { Write-Error $_ } }
```

如果本机安装了 `actionlint`，同时运行 `actionlint .github/workflows/build-release.yml .github/workflows/publish-release.yml`。完整发布验证必须在 GitHub Actions 上进行，因为 tag 推送、跨 job artifact 下载、Release Notes 的贡献者查询和 GitHub Release 创建都依赖仓库权限与 `GITHUB_TOKEN`。
