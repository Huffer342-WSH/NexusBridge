# 配置说明

NexusBridge 使用 JSON 配置。CLI、浏览器服务和桌面端统一通过 `internal/runtimeconfig` 解析配置与数据目录。

开发构建和测试默认使用仓库的 `data/`，配置文件为 `data/config.json`；文件不存在时会自动生成。正式构建默认使用系统用户配置目录下的 `NexusBridge`：Windows 对应 `%AppData%\NexusBridge`，Linux 通常对应 `$XDG_CONFIG_HOME/NexusBridge` 或 `~/.config/NexusBridge`。

所有运行形态首次启动都会安装程序内置的 KamePT 到 `sites/html/kamept.json`，并安装通用站点索引规则到 `sites/html/common/nexusphp_search.json`。主配置、同名站点文件和同名索引规则都只在目标不存在时排他创建，已有文件保持原内容，不会被启动或升级覆盖。`NEXUSBRIDGE_DATA_DIR` 可覆盖数据根目录；旧的 `NEXUSBRIDGE_DESKTOP_DATA_DIR` 仅为兼容保留。显式传入 `--config` 时，其所在目录成为数据根目录。

Docker 一体化镜像固定设置 `NEXUSBRIDGE_DATA_DIR=/config/nexusbridge`，首次启动安装适用于容器的 `config.json`，其中 `server.host` 为 `0.0.0.0`、qB 地址为 `http://127.0.0.1:8080`。qBittorrent 配置位于 `/config/qBittorrent`，mihomo 配置位于 `/config/mihomo`；三者均通过同一个 `/config` 卷持久化，已有配置不会被镜像默认值覆盖。部署细节见 [Docker 说明](../docker/README.md)。

Mihomo Provider 设置默认读取 `~/.config/mihomo/config.yaml`；当该目录不存在且设置了 `XDG_CONFIG_HOME` 时，使用 `$XDG_CONFIG_HOME/mihomo`。`NEXUSBRIDGE_MIHOMO_CONFIG_DIR` 可显式覆盖默认目录，Docker 镜像将其设为 `/config/mihomo`。WebUI 中选定的目录保存在 NexusBridge 数据库，新增 Provider 只追加 `proxy-providers` 节点，不覆盖同名 Provider。

正式版还会在可执行文件旁读取 `nexusbridge.bootstrap.json`：

```json
{
  "data_dir": "data"
}
```

绝对路径直接使用；相对路径以可执行文件目录为基准。旁置文件不存在时才回退用户配置目录。仓库的 `nexusbridge.bootstrap.example.json` 可作为模板。

默认值：

- `server.host`：`0.0.0.0`
- `server.port`：`8090`
- `storage.path`：`nexusbridge.db`
- `storage.sqlite.busy_timeout_millis`：`10000`
- `storage.sqlite.max_open_conns`：`4`
- `storage.sqlite.cache_kib`：`16384`
- `storage.sqlite.mmap_bytes`：`67108864`
- `storage.sqlite.synchronous`：`NORMAL`
- `sites_dir`：`sites/html`
- `logging.level`：`info`
- `auth.enabled`：`false`
- `network.mode`：`system`
- `video_thumbnail.ffmpeg_path`：空字符串，从 `PATH` 查找

`storage.path` 指向业务元数据库；同目录自动创建同名 `.index.db` 派生索引库、`torrents/` 内容寻址文件目录、`covers/` 封面缓存目录和 `thumbnails/` 视频缩略图缓存目录。WAL、`temp_store=MEMORY`、外键和写事务 `IMMEDIATE` 固定启用，SQLite 子项只开放锁等待、连接池、页缓存、mmap 与同步级别。派生索引丢失时会从元数据重建；它不保存唯一数据。完整布局和表职责见[存储与数据库](storage.md)。

`video_thumbnail.ffmpeg_path` 留空时分别从进程 `PATH` 查找 `ffmpeg` 和 `ffprobe`。指定 FFmpeg 可执行文件时，FFprobe 优先使用同目录文件，再回退 `PATH`。配置在启动时读取，修改后需要重启；工具缺失不会阻止启动，只会让缩略图请求返回错误并由 WebUI 回退为视频图标。一体化 Docker 镜像使用 Alpine 发行版的动态链接 FFmpeg 包，包含 CLI 及其共享 libav 运行库；当前版本仍只调用 CLI，不通过 C API。

当前开发版不执行旧库迁移。启动时若精确识别到旧 NexusBridge BLOB schema，会删除配置路径对应的主库、WAL/SHM 和派生索引并创建新库；未知数据库会拒绝覆盖。`synchronous=NORMAL` 是默认的 WAL 平衡策略；`VACUUM` 不自动执行，`PRAGMA optimize` 每日及正常关闭时执行。

站点设置页另有保存到 SQLite `app_settings` 的全局抓取设置 `max_pages`，默认 `3`、范围 `1` 至 `100`。增量、固定页数、首页自动抓取、周期计划和 CLI 抓取统一受该上限约束，不写入主 JSON 配置。媒体页选择单站点时自动抓取该站点，选择“全部站点”时并发抓取所有已保存 Cookie 的站点。

“设置 → 媒体库”的 `interval_minutes` 同样保存到 SQLite `app_settings`，由所有媒体库共用。默认 `360` 分钟（6 小时），范围 `0` 至 `1440`；`0` 关闭周期字幕扫描，但保留启动扫描、人工重扫和播放时按需生成。保存后立即生效，不写入主 JSON 配置。

示例：

```json
{
  "server": {
    "host": "0.0.0.0",
    "port": 8090
  },
  "storage": {
    "path": "nexusbridge.db",
    "sqlite": {
      "busy_timeout_millis": 10000,
      "max_open_conns": 4,
      "cache_kib": 16384,
      "mmap_bytes": 67108864,
      "synchronous": "NORMAL"
    }
  },
  "sites_dir": "sites/html",
  "logging": {
    "level": "debug",
    "file": "logs/nexusbridge.log",
    "log_sensitive_fetch": false
  },
  "auth": {
    "enabled": false,
    "username": "",
    "password": ""
  },
  "qbittorrent": {
    "auth_mode": "uid",
    "url": "http://127.0.0.1:8080",
    "api_key": "",
    "username": "",
    "user_id": "",
    "password": "",
    "category": "nexusbridge",
    "tags": ["nexusbridge"],
    "auto_sync": true,
    "sync_interval_seconds": 3,
    "inactive_sync_interval_seconds": 30,
    "disconnected_sync_interval_seconds": 60
  },
  "network": {
    "mode": "system",
    "proxy_url": "",
    "no_proxy": "localhost\n127.*\n192.168.*"
  },
  "video_thumbnail": {
    "ffmpeg_path": ""
  }
}
```

完整示例位于 `data/config.example.json`。站点不通过主配置的 `sites[]` 配置；运行时只配置 `sites_dir`，服务会加载目录中的多个站点 JSON。

`auth.enabled=true` 时必须配置 `auth.username` 和 `auth.password`。当前骨架只提供登录接口和 WebUI 登录流程，完整 API 鉴权可在后续认证里程碑补齐。

## 日志

`logging.level` 支持 `debug`、`info`、`warn`、`error`。日志会输出到终端；配置 `logging.file` 后会同时追加写入文件。

`logging.log_sensitive_fetch=true` 时可输出额外请求头用于调试，但 `Cookie` 始终脱敏且只记录名称，不会输出值。正式发布或共享日志前仍建议改为 `false`。

默认示例把日志文件写入数据目录下的 `logs/nexusbridge.log`。

## 网络代理

站点、封面、恢复下载与 Mihomo 模板请求共用应用的 HTTP 代理配置。qBittorrent 主机自动加入直连列表。

- `network.mode`：`system`、`manual` 或 `direct`，默认 `system`。
- `network.proxy_url`：仅在 `manual` 时必填；支持 `http://`、`https://` 和 `socks5://`，省略协议时按 HTTP 代理处理。
- `network.no_proxy`：一行一个直连规则；可使用 `127.*`、`192.168.*` 等 IPv4 通配符以及 `*.example.com` 域名通配符。

系统代理使用服务进程继承的 `HTTP_PROXY` 和 `HTTPS_PROXY`。手动代理对两种协议使用指定地址，直连模式忽略代理。配置中的 `network.no_proxy` 支持通配符、IP 地址和 CIDR。容器内的 `127.0.0.1` 指向容器自身。

“设置 / 网络代理”将配置保存到 SQLite，优先级高于主配置。保存后新请求立即使用新的代理和绕过规则。正在传输的请求沿用原连接。应用不会为失败请求擅自改用其他代理。

## 抓取凭据

当前抓取阶段只支持通过外部 cookie 访问页面，不实现账号密码登录。

正式运行时，WebUI 的 `设置 / 站点` 页面可以为每个站点分别保存 `Cookie` 和 `User-Agent`。服务端会把 cookie 写入 SQLite 的 cookie 表，并按站点基础 URL 隔离；API 响应只返回 `has_cookie`，不回显 cookie 明文。

所有生产站点请求统一在发起前选择 Cookie：同主机发送当前站点全部 Cookie，跨主机默认不发送。需要跨主机复用指定 Cookie 时，在所属站点 JSON 顶层配置 `request_rules`：

```json
{
  "request_rules": [
    {
      "domain_suffix": "p.kamept.com",
      "cookie_names": ["cf_clearance"]
    }
  ]
}
```

`domain_suffix` 只填写主机名，不包含协议、端口、路径或通配符；匹配主机本身及其点分隔子域。`cookie_names` 是区分大小写的名称白名单，禁止留空。站点存在多个图片或下载资源域时可以配置多条规则，多个规则命中时采用最长后缀。站点 `domain` 同主机默认使用该站点全部 Cookie；封面位于未匹配的外部图床时不发送站点 Cookie。指定 Cookie 缺失时仍尝试无 Cookie 请求并在日志中记录缺失名称。重定向到新主机时会重新匹配规则，不继承上一跳 Cookie。

KamePT 图片域通常还要求与 `cf_clearance` 配套的浏览器 User-Agent；两者均通过 WebUI 的站点凭据设置更新。实际 Cookie 值不得写入站点定义。仓库参考定义已包含规则，已复制到 `data/sites/html` 的旧文件不会自动迁移。

最终版本中，cookie 和账号密码应加密存储到 SQLite 或用户指定的安全文件中，不能以明文写入示例配置或提交到仓库。

## qBittorrent

`qbittorrent.url` 填写 WebUI 根地址，例如 `http://127.0.0.1:8080`。

`qbittorrent.auth_mode` 支持：

- `uid`：使用 qBittorrent 原生登录接口，提交 `username` 或 `user_id` 与 `password`，服务端获取 `SID` cookie 后调用后续接口。
- `api_key`：不调用登录接口，后续请求携带 `Authorization: Bearer ...`、`X-API-Key`，并在填写用户标识时携带 `X-User-ID`。该模式用于支持代理或扩展认证环境。

`username` 和 `user_id` 当前都可填写；服务会在保存时互相补齐，便于兼容不同命名习惯。

WebUI 的 `设置 / qBittorrent` 页面保存时，会把地址、认证方式、用户名、分类、标签和三个轮询间隔写回当前 `config.json`；密码和 API Key 只保存在 SQLite `app_settings`，JSON 中保持为空。密码或 API Key 输入框留空时，服务端保留数据库中的已有值。旧 JSON 若含有这两个敏感字段，启动时会先写入数据库再清空文件字段。

该页面同时控制增量刷新：`auto_sync` 默认启用；配置加载完成或重新启用轮询时会立即建立一次运行态，连接正常且媒体页位于前台时使用 `sync_interval_seconds=3`，页面隐藏或位于其他页面时使用 `inactive_sync_interval_seconds=30`，连接失败后使用 `disconnected_sync_interval_seconds=60` 重试。URL 为空或关闭自动同步时不轮询；显式全量同步成功后仍可使用本次进程中的 progress 筛选。

首次扫描入库时，应用将种子文件按 SHA-256 存入主数据库同级的 `torrents/`。数据库保存相对路径、哈希和大小签名。预览下载时按需重取缺失文件。详见[存储与数据库](storage.md)。

`qbittorrent.category` 和 `qbittorrent.tags` 是全局下载默认值。手动下载使用站点原始标题预览，由用户确认文件、保存路径、分类和是否保持暂停。

分类和标签会同步到 SQLite。qB 离线时接口可返回缓存并标记 `stale/error`。分类按完整名称处理，不隐式创建父节点。

支持精确添加 v1 和包含 v1 的 hybrid 种子。已存在的 qB 任务保持原文件选择。新任务在停止状态下设置并回读文件优先级，核对成功后才按用户选择启动。纯 v2 种子可以缓存，暂不支持选择下载。

## Mihomo 代理订阅

在“设置 / Mihomo”选择配置目录，容器默认使用 `/config/mihomo`。可通过 `NEXUSBRIDGE_MIHOMO_CONFIG_DIR` 指定默认目录。读取时只展示 Provider 名称和是否已配置地址。目录中没有 `config.yaml` 时，首次导入会用模板创建配置，默认禁用局域网访问。

- 默认使用内置的 `internal/mihomo/mihomo-provider-template.yaml`。选择 [GitHub 发布版](https://github.com/Huffer342-WSH/routing-rules/blob/configs/mihomo-provider-template.yaml) 后，仅在确认导入时从固定的原始文件地址读取。下载失败或模板无效会停止导入。
- 选择“按月”或“定量”，输入名称和 HTTP(S) 订阅地址。节点前缀使用 `[按月・名称] ` 或 `[定量・名称] `，与模板中的分组过滤器对应。重复导入同名同类型的订阅会被拒绝。
- 已有配置默认仅追加 Provider。勾选同时应用模板并确认后，应用先在同目录保存 `config.yaml.*.bak`，再替换代理组、规则集、分流规则和 DNS。已有 Provider、监听端口、控制器和密钥保留。需要恢复时，将备份还原为 `config.yaml` 并重载 Mihomo。
- 订阅地址保存在配置文件中。请保护原文件和备份，勿提交。导入后需重载 Mihomo，由 Mihomo 自行拉取节点。NexusBridge 的网络代理模式仍由“网络代理”单独控制。

## 媒体库与展示

通过“媒体库”管理目录、继承设置和剧集；旧配置中的 `llm`、`rules` 和 `media_library` 字段会被忽略。

媒体页的列表/卡片布局、卡片宽度和标题展示策略保存在浏览器 `localStorage`，不新增服务端配置。站点封面缓存策略（WebP 编码、冷却重试与 `Cache-Control`）见 [站点抓取与解析](modules/site.md)。

## 站点解析 JSON

正式应用通过 `sites_dir` 加载多个站点 JSON。默认值是相对于数据根目录的 `sites/html`，也可以配置为绝对目录。

媒体筛选的促销选项复用站点检索定义：对应的 `html.search.fields.selects[]` 设置 `role: "promotion"`，每个 option 使用 `filter_value` 声明和列表页 `promotion_class` 对应的稳定值。聚合选项可使用 `filter_value: "all"`，媒体筛选下拉会忽略它；普通种子使用 `normal`。

本地测试可以把站点 JSON 放在 `data/sites/html`。该目录已被 `.gitignore` 忽略，不应随发布提交。

站点 JSON 只使用新格式，顶层字段与 `nexus-media` 风格一致：

- `id`：站点标识。
- `name`：站点名称。
- `domain`：站点基础地址。
- `encoding`：页面编码。
- `attendance_page_url`：可选签到页面，只允许相对地址或与 `domain` 同源的绝对地址；缺失时回退到 `attendance.php`。
- `html.search.paths[]`：浏览或搜索入口路径。
- `html.search.params`：搜索参数模板。
- `html.search.fields`：搜索框补完字段，由离线或在线 HTML 解析写入。该字段是对象，包含 `checkboxes`、`selects`、`ranges`、`keyword`、`tags`；checkbox 按分组嵌套，例如分类写在 `checkboxes[].name="cat"` 组内，select/tag 带 `options`，range 带 `begin/end`，`tag_id` 带 `exclusive: true`。
- `html.category`：分类配置。
- `html.torrents.list.selector`：种子列表行 selector。
- `html.torrents.fields`：种子列表字段提取规则。解析器会读取 `selector`、`attribute`/`attributes`、`filters`、`remove`、`after` 和 `split` 来提取 ID、标题、分类、链接、副标题、发布时间、体积、做种/下载/完成数与标签；未配置的字段会回退到 NexusPHP 默认结构。

内置通用 NexusPHP 搜索框规则会安装到 `sites/html/common/nexusphp_search.json`。该文件只描述如何从 HTML 识别 checkbox、select、range、keyword 和 `tag_id`，不是站点定义，加载站点时会忽略子目录。

字段过滤器当前支持 `re_search`、`replace`、`querystring` 和 `dateparse`。KamePT 这类列表页中，`tags` 可由副标题文本通过 `after`、`remove`、`split: "whitespace"` 拆出，并用 `max_length` 限制单个 tag 长度；官方彩色 `span` 标签应写入 `tag_ids`，避免和副标题拆词混用。

HTML 解析测试使用同一新格式 fixture：`tests/fixtures/site_parse_config.json`。
