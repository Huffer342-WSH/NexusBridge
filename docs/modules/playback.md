# 媒体播放与缩略图

播放页统一处理数据库种子、qB 任务、本机文件和本地剧集。NexusBridge 仅读取同机源文件并通过 `http.ServeContent`（Range / HEAD / 条件请求）传给浏览器，视频保持原画，不调整 qB 下载优先级。

## 入口与归属识别

| 来源 | 页面 URL | 清单 API |
| --- | --- | --- |
| 本地剧集 | `/play/series/:series_id?path=<绝对路径>` | `GET /api/series/{series_id}/playback?path=...` |
| 数据库种子 | `/play/:site_id/:torrent_id?file=<qB 相对名>` | `GET /api/torrents/{site_id}/{torrent_id}/playback?file=...` |
| 仅 qB 任务 | `/play/qb/:hash?file=<qB 相对名>` | `GET /api/playback/qb/{hash}?file=...` |
| 本机文件 | `/play/file?path=<绝对路径>` | `GET /api/playback/file?path=...` |

本机文件入口按以下顺序识别归属，并将普通文件 URL 规范化（剧集入口始终保持 `/play/series/:series_id`）：

1. 规范化为本机绝对路径，遍历实时 qB 任务文件清单做精确路径匹配。
2. 命中 qB 后再按 hash 查找数据库种子：命中则升级为数据库种子上下文，仅命中 qB 则升级为 `qb` 上下文，否则保留 `file` 单文件上下文。

默认文件优先选择完整视频 → 完整音频 → 完整图片 → 进度最高的可用文件（零进度禁用）。

### 播放来源与返回

顶部返回链接和删除成功页使用相同的[来源参数](../frontend.md#状态存放边界)。规范化地址、选集和播放页内切换文件时保留原来源，不用当前播放文件覆盖原目录。

- 显式来源优先。全部视频返回 `/videos`，文件返回 `/files?path=<原目录>`，媒体库返回对应详情，缺少库 ID 时返回媒体库列表。
- 直接访问 `/play/file` 未指定来源时，从原始路径推导父目录并保留 `from=files` 和 `dir`，识别为 qB 或站点种子后仍返回该目录。剧集默认返回媒体库，其他无来源播放页默认返回站点。

### qB 删除范围

已知单文件任务点击“删除任务和文件”立即执行，零确认。多文件或文件数未知时，删除整任务及文件须在弹窗确认，取消不提交。仅删除任务时保留磁盘文件。

多文件任务只允许对已完成且可用的文件执行单文件删除，未完成时仍可管理整任务。删除最后一个可播放视频时，弹窗区分“仅删除此文件”和“删除整个任务和文件”。前者取消该文件下载并保留其他文件，后者连同字幕、封面等一起删除。若只选了该文件，建议删除整任务和文件。切换播放目标后旧确认失效。

## 页面与播放器分派

- 播放路由使用独立布局外壳，不加载主界面数据，也不触发站点页（`/media`）自动抓取。
- 左侧为媒体画布与可选种子简介（含 qB 归属时支持单文件/整任务管理）；右侧为“选集（仅剧集）/ 种子文件（仅 qB）/ 浏览（`POST /api/files/browse`）”三标签窗格，下方展示其他含完整音视频的数据库种子。
- 从目录浏览切换媒体时保持当前目录与标签，仅局部切换播放器避免整页闪烁。
- 播放器懒加载并由 `webui/src/config/mediaPlayer.ts` 选择：视频默认 `artplayer`（可选 `native`）、音频默认 `vidstack`（可选 `native`）、图片固定原生查看器。
- Artplayer 提供原生和网页全屏。移动端全屏使用同地址历史项，返回先退出全屏并保留播放位置。
- MKV 内嵌文本字幕与手动外挂字幕详见 [视频字幕](subtitles.md)；本地剧集选集与集数识别详见 [媒体库与本地剧集](media-library.md)。

## MKV 兼容音频

- 当前 MKV 默认音轨（无默认标记时取第一轨）为 E-AC-3、AC-3、DTS 或 TrueHD 时，清单提供 `compat_audio_codec`。浏览器缺少对应解码能力时，播放器用 Web Audio 按视频时间调度立体声。视频仍需浏览器支持其编码。
- 原媒体 GET 加 `audio_ms` 复用相同的文件校验，服务端自行确定音轨。FFmpeg 使用缩略图配置的路径，按需输出最多 12 秒的 48 kHz PCM WAV，不写磁盘，不接受客户端指定轨道。并发限制为两路。
- 兼容音频约需额外 1.54 Mbps 带宽，倍速调度会改变音调。自动播放受浏览器限制时需要用户点击。

## 源文件安全边界

- 源文件流接口：`/api/torrents/{site_id}/{torrent_id}/media/{file_index}`、`/api/playback/qb/{hash}/media/{file_index}`、`/api/playback/file/media?path=...`（均支持 `GET`/`HEAD`）。
- qB 入口每次按 hash 和文件索引重读实时清单，不信任客户端提交的相对路径；拒绝绝对路径与 `..` 越界，解析符号链接后确认目标普通文件仍位于任务实际 `save_path` 内。
- 本机文件入口与文件管理器共用本机文件系统访问边界，不提供远程路径映射；含敏感目录名的 URL 不应公开分享。

## 媒体缩略图与图片预览

文件浏览、文件选择器及播放器右侧列表通过 `MediaThumbnail.vue` 固定占位 + 原生 `loading="lazy"` 展示预览，失败时静默回退原图标，不影响浏览或播放：

- **图片不生成缩略图缓存**：本机图片直接使用 `/api/playback/file/media?path=...`，qB 选集图片复用自身 `stream_url`；取消淡入延迟并提高加载优先级，不写入 `thumbnails/`。
- **视频按需生成单张 JPEG**：清单接口仅返回 `thumbnail_url`（不运行 FFmpeg），浏览器真正请求 `/api/.../thumbnail` 时才执行生成并复用上述源文件边界校验。
- **生成参数与缓存**：
  - 缓存位于主库同级 `thumbnails/<路径哈希前两位>/<路径哈希>/<内容指纹>.jpg`（指纹含规范路径、大小、修改时间与版本），不写 SQLite；源文件变化生成新版本后自动清理该路径旧 JPEG，不做全局 GC。
  - FFprobe 探测时长后在 `10%` 处取帧（探测失败或缺失回退 `5s`），按原比例输出长边不超过 960 像素的 JPEG，小尺寸视频不放大。总超时 `30s`，同目录临时文件原子重命名提交（提交前复查源文件未变）。
  - 并发控制：同规范路径进程内互斥串行；全局最多 `2` 路并发 FFprobe/FFmpeg；失败不写负缓存，响应 `Cache-Control: no-store`，成功响应带 `ETag`、`private, no-cache`、`nosniff`。
  - FFmpeg 和 FFprobe 的查找规则见[配置说明](../config.md)。

## 代码导航

| 职责 | 代码 |
| --- | --- |
| 播放上下文、归属识别与流边界 | `internal/core/playback.go`、`internal/core/models_playback.go` |
| MKV 兼容音频 | `internal/core/playback_audio.go`、`webui/src/components/player/compatAudio.ts` |
| 视频缩略图与 FFmpeg 缓存 | `internal/core/video_thumbnails.go`、`internal/core/videothumbnail/service.go` |
| 字幕（MKV / 外挂） | `internal/core/playback_subtitles.go`、`playback_external_subtitles.go`、`subtitleartifact/service.go` |
| HTTP 路由与响应 | `internal/server/server.go`、`internal/server/handlers_playback.go` |
| WebUI 播放与缩略图 | `webui/src/views/playback/PlaybackView.vue`、`MediaThumbnail.vue`、`components/player/`、`config/mediaPlayer.ts` |
