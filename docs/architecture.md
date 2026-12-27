# 架构与代码导航

本文从系统边界逐层下钻到后端分层、核心业务域和关键运行流程，最后给出代码入口。业务细节继续查看[站点抓取](modules/site.md)、[媒体筛选](modules/media-filtering.md)、[媒体库与本地剧集](modules/media-library.md)、[媒体播放与缩略图](modules/playback.md)、[视频字幕](modules/subtitles.md)和[任务恢复](modules/recovery.md)；前端路由、HTTP API、运行配置、存储设计和测试体系分别见 [WebUI 路由](frontend.md)、[API](api.md)、[配置](config.md)、[存储与数据库](storage.md)和[测试](testing.md)。

## 1. 系统全景

NexusBridge 通过同一套 `core` 服务支持 Web、CLI 和桌面端。外部系统只经基础设施适配器接入；业务元数据、派生索引和 torrent 原文件分层保存。

```mermaid
flowchart TB
    User[用户]

    subgraph NexusBridge[NexusBridge]
        direction TB
        UI[WebUI]
        CLI[CLI]
        Desktop[Wails Desktop]
        Adapter[HTTP / Desktop 适配层]
        Core[Core 业务服务]
        Metadata[(metadata SQLite)]
        Index[(derived index SQLite)]
        TorrentFiles[(torrent files)]

        UI --> Adapter
        CLI --> Adapter
        Desktop --> Adapter
        Adapter --> Core
        Core --> Metadata
        Core --> Index
        Core --> TorrentFiles
    end

    Sites[PT 站点] -->|HTML / torrent| Core
    Core -->|Web API| QB[qBittorrent]
    Core -.->|可选| Mihomo[Mihomo 配置]
    User --> UI
    User --> CLI
    User --> Desktop
```

## 2. 后端分层与依赖方向

后端遵循“入口与适配 → 业务编排 → 基础设施”的单向依赖。`core` 决定业务流程，各适配层只负责协议转换和生命周期管理。

```mermaid
flowchart TB
    subgraph Entry[入口与运行时]
        Cmd[cmd/nexusbridge]
        DesktopMain[desktop]
        Runtime[runtimeconfig]
    end

    subgraph Adapter[交互适配层]
        CLIAdapter[cli]
        HTTP[server]
        DesktopAdapter[internal/desktop]
        WebAssets[webui assets]
    end

    subgraph Domain[业务层]
        Core[core]
        CoverCache[core/covercache]
        ThumbnailCache[core/videothumbnail]
        SubtitleCache[core/subtitleartifact]
    end

    subgraph Infra[基础设施层]
        Storage[(storage)]
        Parser[parser]
        Fetcher[fetcher]
        Policy[requestpolicy]
        QBClient[qbittorrent]
        Config[config / network / mihomo]
    end

    Cmd --> CLIAdapter
    DesktopMain --> DesktopAdapter
    Runtime --> CLIAdapter
    Runtime --> DesktopAdapter
    CLIAdapter --> HTTP
    DesktopAdapter --> HTTP
    HTTP --> Core
    WebAssets --> HTTP

    Core --> CoverCache
    Core --> ThumbnailCache
    Core --> SubtitleCache
    Core --> Storage
    Core --> Parser
    Core --> Fetcher
    Core --> Policy
    Core --> QBClient
    Core --> Config
    CoverCache --> Storage
    Parser --> Policy
```

依赖约束：

- `server`、`cli` 和 `desktop` 不复制业务流程，只调用 `core`。
- `core` 可以组合多个基础设施包，基础设施包不得反向依赖 `core`。
- `parser` 只解析定义和 HTML，不直接访问网络、数据库或 UI。
- `storage` 负责持久化语义，不负责调度、下载和页面解析。
- `stringutil`、`urlutil` 是无业务状态的叶子工具包，可被各层复用。

## 3. Core 业务域

`core` 保持单包以共享事务编排和领域模型，但文件按三个业务域组织。`app.go` 只负责组装共享依赖和生命周期。

```mermaid
flowchart LR
    App[app.go<br/>依赖组装与生命周期]

    subgraph SiteDomain[站点与种子目录]
        SiteCatalog[site_catalog / site_requests]
        SiteFetch[site_fetch / site_attendance / site_schedule / scheduler]
        TorrentCatalog[torrent_catalog / torrent_detail / torrent_files]
        Covers[covers / covercache]
    end

    subgraph QBTasks[qB 与媒体文件]
        QB[qb / qb_catalog]
        Sync[qb_poll / qb_sync]
    end

    subgraph Recovery[文件与恢复]
        Files[file_manager / torrent_size_index]
        Search[recovery_search / recovery_match]
        Recover[recovery / recovery_control / recovery_batch]
        Path[recovery_path / recovery_category]
    end

    App --> SiteCatalog
    App --> QB
    App --> Files

    SiteCatalog --> SiteFetch --> TorrentCatalog
    TorrentCatalog --> Covers
    TorrentCatalog -->|手动选择下载| QB --> Sync
    Sync --> Files
    Files --> Search --> Recover
    Path --> Recover
    Recover --> QB
```

站点扫描更新种子目录和种子文件。用户在站点页确认文件选择后，应用按哈希将种子发送到 qB。站点每日签到和定时扫描共用调度器、站点锁和 Cookie 请求入口，各自保存配置及运行状态。

### 领域模型与转换

```mermaid
flowchart LR
    ParserModel[parser types]
    StorageModel[storage records]
    CoreModel[core models_*]
    APIModel[server JSON]
    WebModel[webui types]

    ParserModel -->|converters.go| CoreModel
    StorageModel -->|converters.go| CoreModel
    CoreModel -->|handlers_*.go| APIModel
    APIModel -->|api.ts| WebModel
```

`models_site.go`、`models_torrent.go`、`models_qb_catalog.go`、`models_download.go`、`models_recovery.go` 和 `models_qb_sync.go` 按领域承载跨适配层模型；`converters.go` 集中处理 parser、storage 与 core 之间的转换。

## 4. 关键运行流程

### 4.1 站点扫描与手动下载

首页、手动、定时和 CLI 扫描都使用 `site_fetch.go`。每页解析成功后保存种子和扫描进度，更新置顶状态并缓存新种子的元数据。用户确认下载后，`manual_files.go` 按站点 ID、种子 ID 和预览哈希重新核对文件。qB 已存在相同哈希时返回 `exists`。新任务按文件清单设置下载优先级，回读成功才允许启动。详见[站点抓取](modules/site.md)。

### 4.2 qB 同步与恢复

后端共享一个 qB 增量游标。进度、速度、状态和 ETA 保存在内存，哈希、分类、标签和保存路径等稳定关联写入派生索引。站点页只展示种子，独立的全部视频页按文件路径合并媒体库扫描结果和 qB 视频。恢复流程使用大小多重集签名缩小候选，再根据种子文件与磁盘内容校验。详见[任务恢复](modules/recovery.md)。

### 4.3 同机源文件播放

```mermaid
flowchart LR
    Card[媒体卡片] --> Playback[WebUI 播放页]
    Files[文件管理器] --> Detect[文件归属识别]
    Series[剧集目录缓存] --> Detect
    Detect --> Playback
    Playback --> Manifest[统一播放上下文 API]
    Manifest --> QB[qB 文件清单]
    Manifest --> Catalog[(本地种子与 hash)]
    Playback --> Browse[当前目录浏览]
    Manifest --> Subtitle[MKV 文本字幕轨]
    Playback -->|Range / HEAD| Stream[源文件流 API]
    Stream --> Validate[hash + 文件索引<br/>路径与普通文件校验]
    Validate --> LocalFile[(同机 qB 下载文件)]
    LocalFile -->|原始字节| Browser[浏览器解码]
    Playback -->|懒加载 thumbnail_url| Thumbnail[按需缩略图 API]
    Thumbnail --> Validate
    Validate --> FFmpeg[FFprobe / FFmpeg CLI]
    FFmpeg --> ThumbnailFiles[(thumbnails JPEG)]
    ThumbnailFiles --> Browser
```

播放入口可来自数据库种子、文件管理器或本地剧集，统一经实时 qB 文件清单匹配并按 hash 补全数据库详情，共享同一播放上下文与字节范围传输（保留原视频、支持独立兼容音频、不调整下载优先级）。视频缩略图仅在请求 `thumbnail_url` 时按需以 FFprobe/FFmpeg 生成 JPEG 缓存；MKV 内嵌文本轨与外挂字幕共用 `subtitles/` 产物缓存并支持 JASSUB/WebVTT 回退。细则见[媒体库与本地剧集](modules/media-library.md)、[媒体播放与缩略图](modules/playback.md)与[视频字幕](modules/subtitles.md)。

## 5. 代码导航

以下按“从入口找到业务，再从业务找到基础设施”的顺序列出主要路径。无需从文件表逐项阅读。

### 5.1 入口与适配

| 路径 | 定位 |
| --- | --- |
| `cmd/nexusbridge/main.go` | 服务版进程入口。 |
| `internal/cli/root.go` | Cobra 命令、参数和进程生命周期。 |
| `desktop/main.go` | Wails 窗口、托盘和单实例入口。 |
| `internal/desktop/runtime.go`、`internal/desktop/assets.go` | 桌面端共享 core/server 生命周期与前端 History 路由回退。 |
| `internal/server/server.go` | HTTP 服务组装和路由。 |
| `internal/server/handlers_sites.go`、`internal/server/handlers_torrents.go` | 站点配置与扫描、种子列表与下载。 |
| `internal/server/handlers_videos.go`、`internal/server/handlers_playback.go` | 全部视频、播放清单、源文件与兼容音频、缩略图和字幕。 |
| `internal/server/handlers_qb.go`、`internal/server/handlers_recovery.go` | qB 任务及文件操作、封面、文件浏览与恢复。 |
| `internal/server/handlers_media_libraries.go`、`internal/server/handlers_series.go` | 媒体库和剧集。 |
| `internal/server/handlers_session.go`、`internal/server/handlers_logs.go`、`internal/server/handlers_settings.go` | 会话与健康检查、日志和全局设置。 |
| `internal/server/handlers_mihomo.go` | [Mihomo 实例与订阅 API](api.md#mihomo-实例与订阅)。 |
| `internal/server/http_helpers.go` | JSON 响应、查询参数和静态 WebUI 服务。 |
| `internal/runtimeconfig/` | 数据目录、配置文件、内置站点和构建模式。 |

### 5.2 Core 业务入口

| 业务域 | 主要文件 |
| --- | --- |
| 应用组装 | `app.go`、`services.go`、`converters.go`、`helpers.go` |
| 站点、种子、媒体库、剧集与播放 | `site_catalog.go`、`site_requests.go`、`site_attendance.go`、`site_fetch.go`、`site_schedule.go`、`scheduler.go`、`torrent_*.go`、`media_libraries.go`、`series.go`、`series_episode.go`、`playback.go`、`playback_audio.go`、`playback_subtitles.go`、`playback_external_subtitles.go`、`subtitle_automation.go`、`video_thumbnails.go`、`covers.go`、`cover_images.go` |
| 下载与 qB | `manual_files.go`、`qb_files.go`、`qb_file_delete.go`、`qb_management.go`、`qb_videos.go`、`qb_cover.go`、`videos.go`、`qb.go`、`qb_catalog.go`、`qb_poll.go`、`qb_sync.go` |
| 文件与恢复 | `file_manager.go`、`qb_file_index.go`、`file_favorites.go`、`torrent_size_index.go`、`recovery*.go` |
| 网络代理与 [Mihomo 实例管理](config.md#mihomo-代理订阅) | `network.go`、`mihomo.go`、`mihomo_controller.go`、`mihomo_preview.go`、`mihomo_apply.go` |
| 领域模型 | `models_site.go`、`models_torrent.go`、`models_media_library.go`、`models_series.go`、`models_playback.go`、`models_qb_catalog.go`、`models_download.go`、`models_recovery.go`、`models_qb_sync.go` |

### 5.3 基础设施包

| 包 | 职责与主要文件 |
| --- | --- |
| `internal/storage` | `sqlite.go` 管理 WAL、单写者和双数据库，`schema.go` 定义完整新库；其余文件按 torrent、媒体库/剧集（`media_libraries.go`、`series.go`）、外挂字幕（`playback_subtitles.go`）、搜索/恢复索引、站点扫描/签到、qB 稳定关联、credential 和 cover cache 分域持久化。 |
| `internal/parser` | `definitions.go` 加载站点定义，`parser.go` 提供解析入口，`search_form.go`、`torrent_rows.go`、`pagination.go` 分解页面解析。 |
| `internal/fetcher` | HTTP 请求、重定向和 curl 输入解析。 |
| `internal/requestpolicy` | 域名规则、Cookie 白名单和请求决策。 |
| `internal/qbittorrent` | qB 认证、torrent、文件、分类、标签、控制、同步和元数据 API。 |
| `internal/core/covercache` | 封面文件缓存、状态机和并发控制；持久状态仍由 storage 保存。 |
| `internal/core/videothumbnail` | FFprobe/FFmpeg 按需取帧、文件指纹、原子 JPEG 缓存和并发限制；不写 SQLite。 |
| `internal/core/subtitleartifact` | MKV 内嵌与外挂字幕提取、ASS/VTT 转换、指纹缓存与并发防重。 |
| `internal/logging` | 方括号结构化日志、当前进程最近日志环形缓冲区和实时订阅；不读取历史日志文件。 |
| `internal/config`、`internal/network`、`internal/mihomo` | 配置校验、HTTP 代理切换和 Mihomo Provider 管理。 |
| `internal/stringutil`、`internal/urlutil` | 无状态、无业务依赖的共用工具。 |

### 5.4 WebUI、构建与部署

| 区域 | 主要路径 |
| --- | --- |
| WebUI 入口 | `webui/src/main.ts`、`router.ts`、`App.vue`、`api.ts`、`types.ts` |
| 业务界面 | `webui/src/views/` 下的路由页及专用组件、`webui/src/components/` 下的复用组件。详见 [WebUI 代码导航](frontend.md#代码导航)。 |
| 前端状态与工具 | `webui/src/composables/`、`webui/src/utils/`、`webui/src/config/` |
| 前端行为文档 | `docs/frontend.md`、`docs/modules/media-library.md`、`docs/modules/media-filtering.md`、`docs/modules/playback.md`、`docs/modules/subtitles.md` |
| WebUI 构建 | `webui/package.json`、`vite.config.ts`、`pnpm-lock.yaml` |
| 桌面构建 | `Taskfile.yml`、`desktop/tasks/`、`desktop/resources/` |
| 发布流水线 | `.github/workflows/build-release.yml`、`publish-release.yml`、`build-docker.yml` |
| 容器部署 | `docker/Dockerfile`、`docker/root/`、`docker/compose.yaml` |
| CI 脚本 | `scripts/ci/` |

## 6. 修改时如何定位

```mermaid
flowchart TD
    Change[需要修改功能]
    Change --> Contract{是否改变外部契约?}
    Contract -->|HTTP / JSON| Server[先看 server handlers<br/>再追到 core]
    Contract -->|WebUI 行为| Web[先看 component / api.ts<br/>再追到 handler]
    Contract -->|否，业务规则| Core[从对应 core 业务域开始]

    Server --> Core
    Web --> Server
    Core --> NeedIO{是否涉及外部 I/O?}
    NeedIO -->|数据库| Storage[storage]
    NeedIO -->|站点页面| Site[fetcher + parser + requestpolicy]
    NeedIO -->|qB| QB[qbittorrent]
    NeedIO -->|否| Model[models / services]
```

完成实现后，仅在外部契约变化时同步 API 文档，在运行行为或配置变化时同步配置文档；业务流程细节写入对应的 `docs/modules/` 文档，本文只维护稳定的依赖关系和代码导航。
