# 媒体库与本地剧集

媒体库用统一树形节点组织本机媒体目录，独立于 PT 站点与 qBittorrent 归属，绝不移动、修改或删除源媒体文件。原“本地剧集”现已整合为 `series` 类型叶子节点。

## 节点模型与层级约束

- **`collection`（普通媒体库）**：可无限层级嵌套包含 `collection` 或 `series` 子节点，提供目录边界、设置继承与混合媒体浏览（`/libraries/:library_id`）。
- **`series`（叶子剧集）**：不可作为父节点，保留有序目录扫描缓存、保守集数识别与最后选集，点击直接进入 `/play/series/:series_id`。
- **路径与删除不变量**：
  - 子节点目录必须严格位于父节点至少一个目录内；修改父节点目录时禁止把已有子节点移出范围；拒绝父子循环与同节点内重复/嵌套重叠目录。
  - 节点类型创建后不可变；有子节点的媒体库不可删除；删除仅清理 SQLite 配置与扫描缓存，不触碰磁盘文件。
  - 兼容路由 `/series` 自动重定向到 `/libraries`；兼容接口 `/api/series/*` 与播放路由 `/play/series/:series_id` 继续有效。

## 设置继承

可继承设置存储在 `series.settings_json`，按根节点向下合并，离当前节点最近的显式覆盖生效（整条链未设置时默认关闭）：

- `episode_number_detection`：剧集文件名保守集数识别开关。
- `auto_detect_series`：自动发现子剧集的预留持久化字段。当前编辑器不展示此选项，更新时透传原值，后台不执行自动发现。

## 扫描、缓存与字幕预热

- **触发时机**：创建、编辑、手动重扫与进入剧集播放页时执行同步递归扫描；列表/详情接口只读 SQLite 缓存。同一节点在当前进程内受独立互斥锁保护。
- **扫描范围**：仅保留视频白名单中的普通文件，跳过目录符号链接；父节点扫描和读取缓存时均排除直接子媒体库负责的目录树。新增子库后，详情页重读父库缓存和计数，无需重扫父库。
- **排序与离线容错**：先按目录 `source_order` 分组，再按相对路径自然排序（如 `Episode 2` 在 `Episode 10` 前）。可读目录按单目录事务替换缓存；暂时不可读的目录保留旧缓存但标记目录与视频不可用并记录错误，不覆盖暂不可用的最后选集。
- **MKV 字幕预热**：所有媒体库共用全局周期（`GET|PUT /api/settings/media-libraries`，默认 360 分钟），服务启动 3 秒后、周期扫描与人工重扫会自动将 MKV 放入防重预热队列；细节见 [视频字幕](subtitles.md)。

## 剧集保守集数识别

开启 `episode_number_detection` 后，读取视频缓存时动态派生 `episode_number`、`episode_version` 与 `episode_label`（不写入 SQLite，不改变排序）：

1. 仅按同一扫描根目录和相对父目录分组，组内至少 3 个视频（非视频不计入分母）。
2. 屏蔽 `v2` 等修订版本数字，将候选数字位替换为统一占位生成文件名骨架。
3. 候选聚类需同时满足：覆盖 ≥ 70% 视频、骨架相似度 ≥ 0.84、数字近连续（相邻差值主要在 1–3）。
4. 命中项展示集数（如 `第 06 集 · v2`）并剥离组内重复方括号片段作为短标题；未命中项保持原文件名。

## 选集与播放衔接

进入 `/play/series/:series_id` 重扫后按 **URL `path` → 已保存最后选集 → 自然排序第一项** 选取可用视频（无可播放视频返回 `409`）。所选文件复用统一本机文件归属识别，可自动补全 qB 状态与数据库种子详情，但 URL 始终保持 `/play/series/:series_id?path=...`。用户手动切换选集时通过 `POST /api/series/{id}/selection` 持久化最后选集。

## 后续范围

- 目录实时 watcher、基于 qB 进度或修改时间稳定窗口的增量检测。
- 按策略自动发现/创建子剧集，以及放宽集合多目录与全局名称唯一约束（迁移为同父节点唯一）。

## 代码导航

| 职责 | 代码 |
| --- | --- |
| 媒体库层级、继承与扫描 | `internal/core/models_media_library.go`、`internal/core/media_libraries.go` |
| 剧集扫描、选集与集数识别 | `internal/core/models_series.go`、`internal/core/series.go`、`internal/core/series_episode.go` |
| 媒体库字幕自动预热 | `internal/core/subtitle_automation.go` |
| SQLite 兼容存储 | `internal/storage/media_libraries.go`、`internal/storage/series.go` |
| HTTP API | `internal/server/handlers_media_libraries.go`、`internal/server/handlers_series.go` |
| 选集短标题 | `webui/src/views/playback/seriesEpisodeTitles.ts` |
| WebUI | `webui/src/views/libraries/MediaLibrariesView.vue`、`webui/src/views/libraries/MediaLibraryDetailView.vue`、`webui/src/views/settings/SettingsMediaLibraries.vue` |
