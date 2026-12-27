# HTTP API 说明

HTTP 服务默认监听 `0.0.0.0:8090`，浏览器版与 Wails 桌面版共用同一套 `/api` 契约（未注册路径返回 `404`）。

## 契约维护原则

- **精确真源**：[docs/api/openapi.yaml](api/openapi.yaml) 是所有已实现路径、请求体、响应结构与状态码的机器可读真源；本文只维护跨接口全局约定与分域索引，不重复复述业务算法细节。
- **同步要求**：增删改接口时，同步更新 `internal/server`、`docs/api/openapi.yaml`、本文及 `webui/src/api.ts` / `types.ts`，并运行 `python scripts/check_docs.py` 校验路由与契约一致。
- 按需生成 TypeScript 类型参考：

```sh
pnpm --dir webui dlx openapi-typescript ../docs/api/openapi.yaml -o src/generated/api-types.ts
```

## 全局约定

- **敏感字段脱敏**：站点 Cookie、qB 密码/API Key、Mihomo 订阅 URL 永不在 GET 响应中回显明文；更新表单留空时保留数据库已有凭据。
- **存储边界**：列表、筛选、轮询读取内存态或 SQLite 缓存，不隐式触发外部站点抓取；qB 实时进度/速度/ETA 仅存内存，不写库。
- **常用状态码**：参数或组合非法 `400`；资源不存在 `404`；状态前置条件未满足（如 qB 运行态未就绪时按进度筛选、剧集无可播放视频）`409`；异步提交成功（如扫描、下载、任务移动/改分类）`202`；上游 qB/外部依赖不可达 `502`；本地媒体/FFmpeg 暂不可用 `503`。

## 接口分域速查

### 健康、会话与实时日志

- `GET /api/health`：健康状态与监听地址。
- `GET /api/session`、`POST /api/session/login`：登录状态与本地会话登录。
- `GET /api/logs`、`GET /api/logs/stream`：当前进程最近 2000 条结构化日志快照与 SSE 实时推送（不读历史日志文件）。

### 站点、扫描与签到（详见 [站点抓取与解析](modules/site.md)）

- `GET /api/sites`、`GET /api/sites/{site_id}/media-filter-options`：已加载站点及单站点筛选定义。
- `GET|POST /api/sites/{site_id}/credential`：站点 Cookie（仅返回 `has_cookie`）与 User-Agent。
- `GET|POST /api/sites/{site_id}/attendance`、`GET|POST /api/sites/{site_id}/schedule`：每日签到与周期扫描计划（`interval_seconds` 为 60–86400 的整分钟秒数）。
- `POST /api/sites/{site_id}/fetch`、`GET /api/site-fetch-jobs`：异步增量/指定页扫描（返回 `202`，同站防重入）与任务历史查询。

### 全部视频

- `GET /api/videos` 合并媒体库扫描缓存和已下载的 qB 视频，以文件为单位返回 `items/total/offset/limit`。支持 `source`、`q`、`sort`、`offset`、`limit` 和 `refresh`。qB 不可用时，缓存中的本机视频仍可浏览，响应包含 `warning`。可选的 `thumbnail_url` 用于在封面旁展示当前文件的截图。来源与去重规则见[媒体筛选](modules/media-filtering.md#全部视频)。
- `GET /api/qb/torrents/{hash}/cover` 优先读取任务中的本地图片，缺失或损坏时使用视频截图。可选 `file_index` 指定回退视频。

### 种子目录、下载与封面（详见 [媒体筛选](modules/media-filtering.md)、[站点抓取与解析](modules/site.md)）

- `GET /api/torrents`：分页筛选列表（`offset`/`limit`≤100、站点、关键词、单站点 `category`/`site_checkbox`/`promotion`、`qb_task`/`qb_progress`、`include_pinned`、`include_qb_videos`），所有条件在分页前执行。`include_pinned=false` 取消置顶优先，保留全部匹配记录。
- `GET /api/torrents/{site_id}/{torrent_id}/cover` 优先返回站点缓存或新获取的封面，失败时回退到同一任务的本地图片或视频截图。站点和 qB 封面接口均支持 `image_only=true` 禁止回退到视频截图。详见[封面持久缓存](modules/site.md#封面持久缓存)。
- `POST /api/torrents/{site_id}/{torrent_id}/download/preview`、`POST /api/torrents/{site_id}/{torrent_id}/download`：种子文件预览与按文件清单选择下载（停止态添加、优先级回读校验后再启动，已有同 hash 返回 `exists`）。
- `GET /api/torrents/{site_id}/{torrent_id}/qb-status`、`POST /api/torrents/{site_id}/{torrent_id}/qb-control`：单种子 qB 实时状态查询与启停控制。

### 媒体库、本地剧集与播放（详见 [媒体库与本地剧集](modules/media-library.md)、[媒体播放与缩略图](modules/playback.md)、[视频字幕](modules/subtitles.md)）

- `GET|POST /api/media-libraries`、`GET|PUT|DELETE /api/media-libraries/{library_id}`、`POST /api/media-libraries/{library_id}/scan`：层级媒体库 CRUD、设置继承与手动重扫。
- `GET|PUT /api/settings/media-libraries`：全局 MKV 字幕周期扫描间隔（`interval_minutes`，0–1440，默认 360）。
- `GET|POST /api/series`、`GET|PUT|DELETE /api/series/{series_id}`、`POST /api/series/{series_id}/scan`、`POST /api/series/{series_id}/selection`、`GET /api/series/{series_id}/playback`：叶子剧集兼容接口与选集持久化。
- `GET /api/torrents/{site_id}/{torrent_id}/playback`、`GET /api/playback/qb/{hash}`、`GET /api/playback/file`、`GET /api/playback/torrents`：统一播放上下文与其他可播放种子。
- `GET|HEAD /api/torrents/{site_id}/{torrent_id}/media/{file_index}`、`GET|HEAD /api/playback/qb/{hash}/media/{file_index}`、`GET|HEAD /api/playback/file/media`：同机源文件字节流（Range/HEAD）。GET 可追加 `audio_ms` 请求 [MKV 兼容音频](modules/playback.md)，返回 `audio/wav`。
- `GET /api/torrents/{site_id}/{torrent_id}/media/{file_index}/thumbnail`、`GET /api/playback/qb/{hash}/media/{file_index}/thumbnail`、`GET /api/playback/file/thumbnail`：按需视频 JPEG 缩略图。
- `GET /api/torrents/{site_id}/{torrent_id}/media/{file_index}/subtitles/{track_id}`、`GET /api/playback/qb/{hash}/media/{file_index}/subtitles/{track_id}`、`GET /api/playback/file/subtitles/{track_id}`：MKV 内嵌文本字幕（默认 VTT，ASS/SSA 可选 `format=ass`）。
- `GET|PUT|DELETE /api/playback/external-subtitle`：普通视频手动外挂字幕路径关联与产物读取。

### qBittorrent、文件浏览与任务恢复（详见 [qB 任务恢复](modules/recovery.md)）

- `POST /api/qb/sync`、`GET /api/qb/poll`：全量关联同步与共享 RID 增量轮询（`video_revision` 通知全部视频页更新）。
- `GET|POST /api/qb/categories`、`GET|POST /api/qb/tags`：完整分类名/标签快照（离线返回缓存并标 `stale`）及创建（`categories?refresh=true` 附带可选 `default_save_path`）。
- `GET|POST /api/qb/torrents/{hash}/files`、`DELETE /api/qb/torrents/{hash}`、`POST /api/qb/torrents/{hash}/manage`：qB 任务内文件优先级/补选/物理删除、整任务移除与分类/目录管理（`manage` 返回 `202` 表示已提交，不代表搬运完成）。
  - 整任务删除传 `delete_files=true` 时实时检查文件归属。文件共享或无法确认独占时返回 `409`，保留任务和文件。传 `false` 可只移除任务。
- `POST /api/files/browse` 默认等待 qB 文件归属索引就绪（`qb_mode: "sync"`），`include_qb: false` 仅返回磁盘条目。索引仅驻留内存，快照有效期 15 秒，任务指纹不变时文件清单最多复用 5 分钟。qB 不可用时仍返回目录及 `qb_error`。
- `qb_mode: "cached"` 立即返回。冷启动、快照过期或失效时，`qb_syncing: true` 表示后台正在刷新，可能附带旧归属。用 `sync` 等待补齐或稍后重查，省略 `qb_syncing` 等同于 false。`qb_synced_at` 标识完整快照的同步时间。`refresh_qb: true` 强制重读任务与文件清单，等待方式仍由模式决定。无修改时间的根条目省略 `modified_at`。
- `GET /api/files/favorites` 读取实例共享收藏，`PUT /api/files/favorites` 以 `{ "items": [{ "path": "/media", "name": "媒体" }] }` 全量替换，空数组清空。最多 50 项，服务端绝对路径规范化后按首次出现顺序去重，可选别名最长 80 个字符。
- `POST /api/qb/recovery/scan` 扫描前核对最新 qB 任务列表，无法核实归属时返回 400。混合目录继续扫描未归属子项。目录读取异常、非普通文件或无匹配且站点检索失败时，条目以 `status: "error"` 和 `reason` 说明原因。
- `POST /api/qb/recovery/preview`、`POST /api/qb/recovery`、`POST /api/qb/recovery/{hash}/action`、`POST /api/qb/recovery/scan`、`POST /api/qb/recovery/batch`、`GET /api/qb/recovery/index`、`POST /api/qb/recovery/index/rebuild`：单条目与批量只读扫描、恢复执行、校验失败后处置及大小签名索引状态/重建。
  - 单项恢复与批量恢复的每个条目均可传 `expected_info_hash` 绑定预览候选的 `info_hash_v1`。所有来源均忽略大小写核对。不一致时单项请求返回 `400`，批量请求将对应条目标为 `failed` 并继续。纯 v2 种子不参与匹配，直接 URL 预览返回 `400`。
  - `action` 仅接受本进程登记且仍暂停的校验或启动失败任务，否则返回 `409`。`start` 或保留文件的 `delete` 成功后登记失效，重启服务也会清空登记。

### 应用设置（详见 [配置说明](config.md)）

- `GET|POST /api/settings/fetch`：全局抓取最大页数 `max_pages`（1–100，默认 3）。
- `GET|POST /api/settings/qbittorrent`：qB 连接、认证模式与三级轮询间隔（敏感凭据仅存 SQLite）。
- `GET|POST /api/settings/network`：网络代理模式（`system`/`manual`/`direct`）与 `no_proxy`。保存后新请求立即生效，qB 主机自动直连。

### Mihomo 实例与订阅

- `GET /api/settings/mihomo`、`POST /api/settings/mihomo/directory`、`POST /api/settings/mihomo/providers` 兼容旧客户端。选择目录只登记只读连接，追加订阅须已接管，旧模板参数不再生效。
- `GET|POST /api/settings/mihomo/instances` 列出实例及默认目录、启动路径建议，或创建只读实例。`GET|PUT|DELETE /api/settings/mihomo/instances/{instance_id}` 读取详情、替换连接设置或移除已退出管理的连接。移除连接保留文件和备份。面板地址独立配置，不拼接密钥。
- `POST /api/settings/mihomo/instances/probe` 探测指定地址或已绑定实例，空请求对象使用本机默认控制端口。`POST /api/settings/mihomo/instances/{instance_id}/authorize` 只向已保存且与确认地址一致的控制器验证密钥。变更控制器会清除授权。
- 详情以启动文件中的订阅为准，纯控制器连接只读。仅在 `live=true` 时使用节点数和更新时间。控制器故障通过 `controller_error` 单独报告，保留文件状态。文件异常见 `config_error`，外部变化仅列字段名。
- `POST /api/settings/mihomo/instances/{instance_id}/preview` 预览初始化、接管、更新模板、删除订阅、恢复原文件、回滚或退出。前三项可选内置、GitHub 或自定义 YAML（最大 512 KiB）。按 `issues` 补选计费类型、保留静态节点、重置定制项或舍弃不支持的订阅，重新预览至签发令牌。
- `POST /api/settings/mihomo/instances/{instance_id}/confirm` 仅提交动作与一次性令牌，绑定实例、文件和模板版本，最长有效 10 分钟。`POST /api/settings/mihomo/instances/{instance_id}/cancel` 作废令牌。退出保留当前文件，恢复原文件会结束接管。
- `POST|PUT /api/settings/mihomo/instances/{instance_id}/providers` 新增订阅或按完整名称改址，留空保留。`POST /api/settings/mihomo/instances/{instance_id}/providers/refresh` 仅更新一条订阅。`POST /api/settings/mihomo/instances/{instance_id}/recover` 重新加载并核实当前版本，成功后解冻。
- 有控制器时写入需指定对端重载路径。操作失败后应重新读取详情，订阅源异常可能已写入文件。冻结期间禁止普通写入，先核实或预览回滚。订阅地址、密钥、原配置和备份正文均不回传。
