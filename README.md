# NexusBridge

NexusBridge 是一个跨平台媒体管理器。它把本机媒体库、NexusPHP 站点和 qBittorrent 放在同一个界面中，支持浏览、播放、选择下载和恢复做种，也能设置网络代理和导入 Mihomo 订阅。

项目提供两种发布形态：

- **NexusBridge Desktop**：自带桌面窗口，适合在 Windows 或 Linux 桌面环境直接使用。
- **NexusBridge WebUI/CLI**：以常驻服务或命令行方式运行，适合 NAS、服务器和远程管理。

两种形态共用同一套 Go 业务层、SQLite 数据和 Vue WebUI。

## 主要功能

### 站点与种子管理

- 通过 JSON 站点定义适配 NexusPHP 站点，站点运行时配置来自 `sites_dir`。
- 抓取并持久化种子列表、详情和 `.torrent` 文件。
- 自动或手动扫描只更新站点目录和种子文件。qB 的稳定关联保存在 SQLite，进度与速度由后端增量同步。
- 在 WebUI 中按站点、站点分类、促销和 qB 任务状态筛选媒体，查看下载状态并启动或停止 qB 任务。
- 从站点、全部视频或文件页播放 NexusBridge 所在机器上的源文件，支持浏览器 Range 请求、MKV 内嵌文本字幕和手动关联外挂字幕，视频保持原画，部分 MKV 音轨支持按需转为立体声；ASS/SSA 优先使用 JASSUB/libass 渲染，并保留 WebVTT 回退。
- 可把本机目录组织为任意层级的媒体库，子库继承父库设置；剧集作为叶子媒体库保留视频扫描、最后选集恢复和保守的集数识别。
- 文件浏览器和播放列表按需显示视频缩略图或原图片预览；视频缩略图由 FFprobe/FFmpeg 首次请求时生成并缓存。
- “全部视频”按实际文件合并 qB 视频和媒体库扫描结果，支持来源筛选、搜索和排序。站点封面不可用时先尝试任务内图片，再取视频截图。
- 可以按文件选择下载、调整优先级、补选和删除，也可以仅移除 qB 任务并保留文件。
- WebUI 可实时查看当前进程最近日志，并在卡片消息与带等级颜色的纯文本视图之间切换。

### 代理设置

- 网络代理可选系统代理、手动代理或直连，支持配置绕过规则。
- 在“设置 / Mihomo”中按月或定量导入代理订阅，可用内置模板或手动选择 [GitHub 发布版](https://github.com/Huffer342-WSH/routing-rules/blob/configs/mihomo-provider-template.yaml)。默认只追加 Provider。选择同时更新分流时，应用会先备份现有配置。详见[配置说明](docs/config.md#mihomo-代理订阅)。

### 文件浏览与 qB 任务恢复

- “文件”页可浏览 NexusBridge 所在机器的文件与目录，按 qB 实时文件清单精确标记已归属内容，并支持管理任务分类、保存位置与删除。
- qB 任务被误删但本地文件完整保留时，可通过本地数据库大小签名、站点搜索或直接 torrent URL 匹配恢复候选；支持单条目恢复和当前目录只读扫描后的一次确认批量恢复。
- 恢复过程不移动或重命名磁盘文件，而是暂停添加任务并通过 qB `renameFile` 映射内部路径，强制校验 100% 完成后自动开始做种。详见 [qB 任务恢复文档](docs/modules/recovery.md) 与 [CHANGELOG.md](CHANGELOG.md)。

## 面向用户：安装与使用

### 选择版本

| 使用场景           | 推荐版本  | 发布文件                                                                               |
| ------------------ | --------- | -------------------------------------------------------------------------------------- |
| Windows 桌面       | Desktop   | `nexusbridge-desktop-windows-amd64.zip`                                                |
| Linux 桌面         | Desktop   | `nexusbridge-desktop-linux-amd64.tar.gz` 或 `nexusbridge-desktop-linux-aarch64.tar.gz` |
| Windows 服务器/NAS | WebUI/CLI | `nexusbridge-webui-windows-amd64.zip`                                                  |
| Linux 服务器/NAS   | WebUI/CLI | `nexusbridge-webui-linux-amd64.tar.gz` 或 `nexusbridge-webui-linux-aarch64.tar.gz`     |

`aarch64` 对应 Go 的 `arm64` 架构名。Linux 桌面版还需要系统安装 GTK4 和 WebKitGTK 6.0 运行库。

### 安装

1. 从发布页下载对应系统、架构和产品形态的压缩包。
2. 解压到独立目录。
3. 保留压缩包中的 `data/config.example.json` 和 `nexusbridge.bootstrap.example.json`，它们是配置参考。
4. 按下文启动 Desktop 或 WebUI/CLI 版。

#### Desktop 桌面版

Windows 直接运行：

```powershell
.\nexusbridge-desktop.exe
```

Linux 在安装 GTK4 和 WebKitGTK 6.0 运行库后执行：

```sh
chmod +x nexusbridge-desktop
./nexusbridge-desktop
```

#### WebUI/CLI 服务版

Windows：

```powershell
.\nexusbridge-webui.exe serve
```

Linux：

```sh
chmod +x nexusbridge-webui
./nexusbridge-webui serve
```

服务默认监听 `0.0.0.0:8090`。发布二进制已内嵌 WebUI，不需要额外携带 `webui/dist/`。

#### Docker 一体化版

一体化镜像同时包含 qBittorrent-nox、NexusBridge 和 mihomo，支持 `linux/amd64` 与 `linux/arm64`。所有应用配置统一持久化到 `/config`，下载数据使用 `/downloads`：

```sh
docker compose -f docker/compose.yaml up -d
docker compose -f docker/compose.yaml logs -f nexusbridge
```

默认端口为 mihomo 代理 `7890`、mihomo WebUI `9090`、qB WebUI `8080`、NexusBridge `8090`、BT `16881/tcp+udp`。qB 首次启动生成的 `admin` 临时密码会出现在容器日志中；登录后应立即修改。配置目录结构、mihomo 控制器安全设置和多架构构建方法见 [Docker 说明](docker/README.md)。

### 数据目录与配置

正式构建默认使用系统用户配置目录：

- Windows：`%AppData%\NexusBridge`
- Linux：`$XDG_CONFIG_HOME/NexusBridge` 或 `~/.config/NexusBridge`

首次启动会创建主配置、SQLite 数据库和日志目录，并安装内置站点定义。配置字段说明见 [docs/config.md](docs/config.md)。

如需便携数据目录，将 [nexusbridge.bootstrap.example.json](nexusbridge.bootstrap.example.json) 复制为可执行文件旁的 `nexusbridge.bootstrap.json`。相对 `data_dir` 以可执行文件目录为基准。

也可使用：

- `NEXUSBRIDGE_DATA_DIR`：临时覆盖默认数据目录。
- `--config path/to/config.json`：显式选择主配置，并以该文件所在目录作为相对路径的数据根目录。

> 当前版本忽略旧的标题整理、筛选规则和媒体订阅配置。已有数据库中的相关记录保留，应用不再执行自动下载、重试或整理。qB 中已有的下载和做种继续由 qB 管理。

### 基本使用流程

1. 在“设置 / 站点”配置站点定义与访问信息。
2. 在“设置 / qBittorrent”配置 qB WebAPI 连接。
3. 抓取站点数据，在“站点”页查看种子和 qB 状态。
4. 在“站点”页预览种子并选择文件，确认发送到 qB。需要定期更新目录时，在“设置 / 站点”中启用定时扫描。
5. 需要恢复任务时，在“文件”页选择已保留的文件或目录，先查看候选和诊断；也可扫描当前目录，选择是否启用网页搜索后一次确认自动恢复全部唯一候选。

不要把站点 Cookie、qB 密码、API Key 或 passkey 提交到仓库。

## 面向开发者：开发与构建

### 开发环境

- Go 1.26.1+
- Node.js 22+
- pnpm 11+
- Wails v3 CLI `v3.0.0-alpha2.117`

初始化依赖：

```sh
go mod download
cd webui
pnpm install
cd ..
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0-alpha2.117
```

开发运行和测试默认使用仓库下的 `data/`。可从 [data/config.example.json](data/config.example.json) 开始配置；不要把真实凭据写入该示例。

### 开发运行

#### WebUI/CLI 服务版

使用两个终端。第一个启动后端：

```sh
go run ./cmd/nexusbridge serve
```

第二个启动 Vite：

```sh
cd webui
pnpm run dev
```

后端默认监听 `0.0.0.0:8090`。Vite 默认使用 `http://127.0.0.1:5173`，将 `/api` 请求代理至本机后端。

#### Desktop 桌面版

```sh
wails3 dev
```

Wails 会启动桌面壳和前端开发服务。桌面入口、资源和平台任务位于 `desktop/`。

### CLI 调试

```sh
go run ./cmd/nexusbridge config check
go run ./cmd/nexusbridge fetch <site>
go run ./cmd/nexusbridge qb sync
```

`serve` 启动已启用的站点扫描与签到计划。`fetch` 执行一次增量分页扫描。`qb sync` 按种子哈希刷新 qB 关联和状态。

### 测试

```sh
python scripts/test.py all
```

快速离线检查使用 `python scripts/test.py go`。全量检查包含生产构建、本机双 qB 和连接实际后端的浏览器测试。工具准备和使用说明见[本地测试约束](docs/testing.md#本地测试约束)。

### 本地构建

WebUI/CLI 服务版：

```sh
wails3 task build:webui
```

Desktop 桌面版：

```sh
wails3 build
```

两个任务都会检查前端依赖、生成 bindings、执行 `pnpm run build` 并构建 Go 程序。可以显式指定平台和架构：

```sh
wails3 task build:webui GOOS=windows ARCH=amd64
wails3 task build:webui GOOS=linux ARCH=amd64
wails3 task build:webui GOOS=linux ARCH=arm64

wails3 build GOOS=windows ARCH=amd64
wails3 build GOOS=linux ARCH=amd64
wails3 build GOOS=linux ARCH=arm64
```

默认输出到 `bin/`。`webui/dist/` 是前端临时构建目录，已被 Git 忽略，不应提交。Linux Desktop 构建需要原生目标架构环境，以及 `build-essential`、`pkg-config`、GTK4 和 WebKitGTK 6.0 开发库。

### GitHub Actions 打包与发布

`.github/workflows/build-release.yml` 负责构建，可通过 `workflow_dispatch` 单独选择 `linux-amd64`、`linux-arm64`、`windows-amd64` 或构建全部平台，也会在推送 `v*` tag 时构建全部平台。构建 workflow 专注打包，不执行测试或 vet；发布步骤拆到可复用的 `.github/workflows/publish-release.yml`。

推送 `v*` tag 时，六个包构建成功后会直接发布 GitHub Release；带连字符的版本 tag（例如 `v0.2.0-beta`）发布为 prerelease，其余 `v*` tag 发布为正式版本。手动运行时，只有选择 `all` 并启用 `publish_release` 才会发布；`release_tag` 留空会按 `Asia/Shanghai` 日期自动创建 `manual-YYYY.MM.DD.<run_number>` tag，并发布为 prerelease。同一天的多次手动发布通过 GitHub run number 区分。发布前会确认 tag 指向生成这些产物的 commit，随后用 `changelogithub` 汇总 Git commit message 和贡献者生成 Release Notes。

手动调试单个平台时保持 `publish_release=false`，不会创建 tag 或 Release。需要手动指定 tag 时只能使用 `v*` 或 `manual-*` 前缀。

复用 CI 构建脚本：

```sh
bash scripts/ci/build-release-linux.sh --arch amd64 --artifact-arch amd64
bash scripts/ci/build-release-linux.sh --arch arm64 --artifact-arch aarch64
```

```powershell
.\scripts\ci\build-release-windows.ps1 -Arch amd64 -ArtifactArch amd64
```

Linux CI 会通过 `--install-system-deps` 安装桌面构建依赖；本地环境如已安装可以省略。

### 使用 act 在 Windows 本地打包

安装 `act` 并启用 Docker Desktop 的 Linux 容器模式后，可在 PowerShell 中复用同一份 GitHub Actions workflow 本地构建并输出压缩包到 `dist/`（不创建 tag 或 Release）：

```powershell
.\scripts\ci\run-act.ps1 -Job linux-arm64 -DryRun  # 检查 workflow 与 runner 映射
.\scripts\ci\run-act.ps1 -Job linux-arm64          # 构建 Linux aarch64（Desktop + WebUI）
.\scripts\ci\run-act.ps1 -Job linux-amd64          # 构建 Linux amd64
```

代理传入、ARM64 QEMU 故障排查、重建 runner 与 `-CollectOnly` 详见 [本地 GitHub Actions 打包](docs/testing.md#本地-github-actions-打包)。

## 更多文档

- [配置说明](docs/config.md)
- [架构说明](docs/architecture.md)
- [HTTP API](docs/api.md)
- [OpenAPI 定义](docs/api/openapi.yaml)
- [测试说明](docs/testing.md)
