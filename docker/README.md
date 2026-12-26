# NexusBridge 一体化 Docker 镜像

本镜像在一个容器内以 s6-overlay 运行三个服务：LinuxServer `qbittorrent-nox`、NexusBridge WebUI/CLI 与 `mihomo`（保留原有 `PUID`/`PGID` 和 `/config` 布局）。镜像同时预置 `ca-certificates`、`nano` 与动态链接 FFmpeg/FFprobe（用途见[配置说明](../docs/config.md)）。

## 快速启动

```sh
docker compose -f docker/compose.yaml up -d
docker compose -f docker/compose.yaml logs -f nexusbridge
```

首次启动时，qBittorrent 会在容器标准输出打印 `admin` 临时密码，登录 `http://<host>:8080` 后应立即修改。

### 默认端口

| 服务 | 容器端口 | 用途 |
| --- | ---: | --- |
| mihomo | `7890/tcp` | mixed HTTP/SOCKS 代理 |
| mihomo | `9090/tcp` | WebUI（`/ui`）与 External Controller（对外暴露前须设置非空 `secret`） |
| qBittorrent | `8080/tcp` | WebUI |
| NexusBridge | `8090/tcp` | WebUI / API |
| qBittorrent | `16881/tcp+udp` | BT 传入连接 |

## 卷与目录布局

所有配置持久化在 `/config`，下载数据挂载到 `/downloads`；默认模板存于镜像内 `/defaults`，首次启动时仅复制缺失文件，重建容器不会覆盖用户配置：

```text
/config/
├── qBittorrent/              # qBittorrent 配置
├── nexusbridge/
│   ├── config.json           # 默认通过 http://127.0.0.1:8080 连接同容器 qB
│   ├── nexusbridge.db        # 主库及同级 .index.db
│   ├── torrents/             # 原始内容寻址 .torrent
│   ├── covers/               # WebP 封面缓存
│   ├── thumbnails/           # 按需视频缩略图
│   ├── subtitles/            # 字幕产物缓存
│   ├── logs/
│   └── sites/
└── mihomo/
    ├── config.yaml           # 不内置节点；支持在 WebUI 或 nano 中配置 proxy-providers
    ├── ui/                   # 预置 MetaCubeXD
    └── *.dat / *.mmdb / cache.db
```

## 构建镜像

```sh
# 本地单架构
docker build -f docker/Dockerfile -t nexusbridge:local .

# 多架构构建（可按需覆盖 QBITTORRENT_IMAGE / MIHOMO_VERSION）
docker buildx build \
  --platform linux/amd64,linux/arm64 \
  --build-arg MIHOMO_VERSION=v1.19.29 \
  -f docker/Dockerfile \
  -t ghcr.io/owner/nexusbridge:latest \
  --push .
```

GitHub Actions 流水线见 `.github/workflows/build-docker.yml`（分别在原生 `ubuntu-24.04` 与 `ubuntu-24.04-arm` runner 并行构建并合并 GHCR manifest）。
