# WebUI 路由与状态边界

WebUI 使用 Vue Router History 模式，浏览器版与 Wails 桌面版共享同一路由表。页面切换写入历史记录，页内筛选、分页和路径切换使用 `replace` 更新当前记录。视觉与组件规范见 [WebUI 美术风格](ui-style.md)。

## 页面路由

| 路径 | 页面 |
| --- | --- |
| `/media` | 站点首页，仅展示站点种子（`/` 重定向至此） |
| `/videos` | 全部视频，合并可用的 qB 文件和已扫描本地视频 |
| `/libraries` | 媒体库目录与剧集管理（`/series` 兼容重定向至此） |
| `/libraries/:library_id` | 媒体库内容：直接子媒体库与扫描媒体 |
| `/play/series/:series_id?path=...` | 本地剧集播放页 |
| `/play/:site_id/:torrent_id?file=...` | 数据库种子播放页 |
| `/play/qb/:hash?file=...` | qB 任务播放页 |
| `/play/file?path=...` | 本机文件播放页 |
| `/files?path=...` | 文件浏览与任务恢复 |
| `/logs` | 当前进程实时日志（SSE，缓冲区 2000 条） |
| `/settings/sites` | 站点凭据、分页扫描、定时扫描与签到（`/settings` 重定向至此） |
| `/settings/media-libraries` | 媒体库全局字幕扫描周期 |
| `/settings/network` | 网络代理 |
| `/settings/qbittorrent` | qBittorrent 设置 |
| `/settings/mihomo` | [Mihomo 实例、代理订阅与分流模板](config.md#mihomo-代理订阅) |

未知路径显示 404 页面，不自动改写为首页；需要登录时，登录完成后继续返回原目标路由。

## 状态存放边界

| 存储位置 | 承载内容 | 约定 |
| --- | --- | --- |
| **URL 查询参数** | `/media` 的分页/站点/搜索/筛选条件、`/videos` 的来源/排序/搜索/分页、`/files` 的 `path`、`/play/*` 的 `file` 或 `path` 及返回来源 `from`、`dir`、`library_id` | 默认值与无效组合自动规范化移除；筛选变化重置 `page=1`；`path` 和 `dir` 可能暴露本机路径，勿公开分享 |
| **浏览器 `localStorage`** | 站点页卡片布局、桌面最小宽度与移动端列数、日志视图模式、文件选择器上次目录、可调弹窗宽度、[MKV 每个视频的字幕选择](modules/subtitles.md) | 仅当前浏览器的纯界面偏好，不写入服务端数据库 |
| **浏览器 `sessionStorage`** | 媒体库目录树展开的节点 ID（`nexusbridge.libraries.expanded`） | 限当前标签页会话，刷新保留，存储不可用时仅保留在内存中 |
| **组件内存状态** | 设置表单草稿、Mihomo 当前实例选择、订阅与密钥输入、模板草稿和预览令牌、弹窗开关、`/files` 的目录前进/后退栈、筛选、排序和两阶段归属状态 | 不进入 URL 或浏览器持久化存储 |
| **服务端 SQLite** | 跨客户端共享的目录收藏（`file_favorites`）、剧集最后选集、媒体库配置、站点与 qB 设置 | 通过 HTTP API 持久化 |

播放地址规范化和选集切换时保留来源。`from=videos` 指向全部视频，`from=files` 携带原目录 `dir`，`from=library` 可携带来源库 `library_id`。缺省值与返回规则见[播放入口](modules/playback.md#入口与归属识别)。

各功能页的交互细则由对应模块文档单源维护：

- 站点和全部视频的筛选参数、文件归属与自动抓取：[媒体筛选](modules/media-filtering.md)
- 媒体库层级、剧集集数识别与选集交互：[媒体库与本地剧集](modules/media-library.md)
- 播放页布局、播放器分派、缩略图与字幕：[媒体播放与缩略图](modules/playback.md)、[视频字幕](modules/subtitles.md)
- 文件页目录浏览与 qB 任务恢复：[qB 任务恢复](modules/recovery.md)

## History 路由回退

- **Web 服务**（`internal/server/http_helpers.go`）：前端深链接返回 `index.html`，未注册 `/api` 返回 `404`。
- **Wails 桌面版**（`internal/desktop/assets.go`）：仅对 `GET/HEAD`、接受 HTML、无扩展名且原响应为 `404` 的导航请求回退 `index.html`，不吞掉静态资源、API 或 Runtime 请求。

## 代码导航

`webui/src/router.ts` 将路由映射到 `webui/src/views/` 下的页面。页面专用弹窗和控件与入口放在同一目录，跨页面复用的组件放在 `webui/src/components/`。`webui/src/App.vue` 协调导航和共享状态，HTTP 客户端与类型见 `webui/src/api.ts`、`webui/src/types.ts`。

| 功能 | 入口 |
| --- | --- |
| 站点与下载 | `webui/src/views/media/MediaView.vue`、`webui/src/views/media/MediaDetails.vue`、`webui/src/views/media/QBStatusFilter.vue`、`webui/src/views/media/TorrentDownloadDialog.vue` |
| 全部视频与共用封面 | `webui/src/views/VideosView.vue`、`webui/src/components/MediaCover.vue` |
| 媒体库 | `webui/src/views/libraries/MediaLibrariesView.vue`、`webui/src/views/libraries/MediaLibraryDetailView.vue` |
| 播放 | `webui/src/views/playback/PlaybackView.vue`、`webui/src/components/player/` |
| 文件与恢复 | `webui/src/views/files/FileManagerView.vue`、`webui/src/views/files/FileAddressBar.vue`、[收藏及任务弹窗](modules/recovery.md#api-与代码入口) |
| 设置与日志 | `webui/src/views/settings/`、`webui/src/views/LogsView.vue` |
| 共用弹窗 | `webui/src/components/FilePickerDialog.vue`、`webui/src/components/ResizableModal.vue` |
