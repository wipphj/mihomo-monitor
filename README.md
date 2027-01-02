# mihomo-monitor

面向本地 **mihomo**（Clash Meta / Nikki tproxy）的纯只读、高性能流量监控与钻取工具。单一 Go 二进制文件内置前端与 SQLite 存储，零外部 CDN 依赖、无地图、无 GeoIP MMDB。

## 界面截图

以下截图取自实际运行页面。

### 监控概览与三栏钻取

![监控概览](docs/screenshots/01-monitor.png)

### 设备维度钻取

![设备维度钻取](docs/screenshots/02-drilldown.png)

### 汇总视图

![汇总视图](docs/screenshots/03-summary.png)

### 配置页

![配置页](docs/screenshots/04-settings.png)

## 核心特性

- **纯只读采集**：通过 WebSocket `/connections?interval=1000` 实时采集连接增量流量（首次快照仅建立基线，重启不产生尖峰），不对 mihomo 发起任何控制或切节点操作。
- **顶部概览**：总流量 / 上传 / 下载 KPI、代理与直连占比、连接协议分布（HTTPS/TLS、QUIC/UDP、DNS/DoH、其他），以及支持单独开关总计 / 下载 / 上传曲线的流量走势图。
- **自适应流量曲线**：根据查询时间范围自动缩放聚合步长（`10m/30m/1h/3h` → 每 1 分钟，`1d` → 每 5 分钟 / 288 点，`3d` → 每 30 分钟，`7d` → 每 1 小时，`30d` → 每 4 小时，`custom` → 自动均匀切分，最高约 300 点），支持悬停查看明细。
- **三栏钻取 UI**：一级排行（设备 / 域名 / 代理 / 规则）→ 二级命中分布 → 连接明细，支持 `近 10 分钟 / 30 分钟 / 1 小时 / 3 小时 / 1 天 / 今天 / 昨天 / 3 天 / 7 天 / 30 天 / 自定义` 时间范围查询，并在自定义面板提供「近 1 小时 / 今天 / 昨天」快捷按钮。
- **细节 / 汇总视图**：细节模式完整展示三栏与连接明细；汇总模式仅保留一级排行和二级分布，隐藏连接明细列。
- **独立配置页**：顶部点击 **配置** 进入，集中管理 `隐藏直连（DIRECT）`、`域名归并` 和 `自动刷新间隔`（3–3600 秒，默认 10 秒）；配置保存在浏览器本地 `localStorage`，切换即生效，不影响后台全量采集与落库。
- **子路径部署**：支持直接部署在 `/sub` 等域名子路径下，兼容反向代理 **保留前缀** 与 **剥离前缀** 两种模式。
- **字典化存储 + 分层 TTL**：SQLite WAL 模式 + 整型字典表（`dim_devices` / `dim_hosts` / `dim_nodes` / `dim_rules`）+ `WITHOUT ROWID` 聚簇聚合表 + 定时批量刷盘（默认 5 秒）+ 每 5 分钟轻量 `WAL checkpoint(PASSIVE)` + 每小时分层 TTL 清理（含 `PRAGMA optimize`，会话 1 天 / 分钟 3 天 / 小时 30 天 / 天 365 天，均可配置）。
- **定时 SQLite 备份（可选）**：配置 `backup.enabled` 后按 cron 表达式（默认每天 03:00）通过独立只读连接执行 `VACUUM INTO`，生成一致性快照并原子落盘到 `backup.dir`（默认数据库同目录下 `backup/`），支持按天数 / 份数清理旧备份。

## 编译与运行

本项目使用纯 Go SQLite 驱动（`modernc.org/sqlite`），支持 `CGO_ENABLED=0` 静态编译，仅依赖 `gorilla/websocket` 和 `modernc.org/sqlite`。

### Linux / macOS

```bash
go mod tidy

# 当前平台
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mihomo-monitor .

# 交叉编译
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o mihomo-monitor .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o mihomo-monitor .
CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -trimpath -ldflags="-s -w" -o mihomo-monitor .
```

### Windows（PowerShell）

```powershell
$env:CGO_ENABLED="0"
$env:GOOS="windows"
$env:GOARCH="amd64"
go build -trimpath -ldflags="-s -w" -o mihomo-monitor.exe .
```

### 启动

```bash
# 使用配置文件启动
./mihomo-monitor -config ./config.json

# Windows
.\mihomo-monitor.exe -config .\config.json

# 命令行直接覆盖常用参数（含子路径 /sub）
./mihomo-monitor -listen 127.0.0.1:18080 -base-path /sub -mihomo-api http://127.0.0.1:9090 -secret your_secret
```

启动后访问 `http://<监听地址>:18080/`（若配置了 `base_path`，则访问对应子路径，如 `http://127.0.0.1:18080/sub/`）。

### Docker

```bash
docker build -t mihomo-monitor .

docker run -d --name mihomo-monitor \
  -p 18080:18080 \
  -v /path/to/config.json:/app/config.json:ro \
  -v /path/to/data:/data \
  --restart unless-stopped \
  mihomo-monitor
```

容器内配置文件中的 `db_path` 建议指向挂载的数据目录，例如 `"/data/mihomo_monitor.db"`；`mihomo_api` 需填写容器内可访问的 mihomo 地址（如宿主机 LAN IP 或 mihomo 容器名）。

也可以使用仓库内置的 `docker-compose.yml`（默认挂载 `./config.json` 和 `./data`）：

```bash
cp config.example.json config.json   # 按需修改 mihomo_api、db_path 等
mkdir -p data
docker compose up -d --build
```

## 配置参数说明

参数优先级：**命令行参数 > 环境变量 > JSON 配置文件 > 默认值**。

| JSON 字段 | 命令行参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- | --- |
| `listen_addr` | `-listen` | `MONITOR_LISTEN` | `"0.0.0.0:18080"` | HTTP 服务监听地址与端口 |
| `base_path` | `-base-path` | `MONITOR_BASE_PATH` | `""` | 子路径前缀，如 `"/sub"`；留空挂载在根路径 `"/"`（自动规范化前导/尾部斜杠） |
| `mihomo_api` | `-mihomo-api` | `MIHOMO_API` | `"http://127.0.0.1:9090"` | mihomo `external-controller` HTTP 地址 |
| `mihomo_unix_socket` | `-mihomo-unix` | `MIHOMO_UNIX_SOCKET` | `""` | 可选 Unix Domain Socket 路径（如 `"/var/run/nikki/api.sock"`），填写后优先使用 |
| `mihomo_secret` | `-secret` | `MIHOMO_SECRET` | `""` | mihomo API 密钥（建议通过环境变量传入） |
| `db_path` | `-db` | `MONITOR_DB` | `"./data/mihomo_monitor.db"` | SQLite 数据库文件路径（自动创建父目录） |
| `poll_interval_ms` | — | — | `1000` | WebSocket `/connections?interval=` 采集间隔（毫秒，低于 `200` 时回退为 `1000`） |
| `flush_interval_sec` | `-flush` | — | `5` | 内存聚合桶批量写入 SQLite 周期（秒，低于 `1` 时回退为 `5`；建议 `5` 或 `10`） |
| `meta_interval_sec` | — | — | `10` | 拉取 `/configs`、`/memory`、`/rules`、`/proxies` 状态周期（秒，低于 `2` 时回退为 `10`） |
| `cache_size_kb` | — | — | `65536` | SQLite 页缓存大小（KB），默认 64MB；小内存路由器建议 `16384` |
| `mmap_size_mb` | — | — | `256` | SQLite `mmap_size` 大小（MB）；设为 `0` 可关闭 mmap |
| `retention_days.sessions` | — | — | `1` | 连接明细表 `conn_sessions` 保留天数 |
| `retention_days.minute` | — | — | `3` | 分钟聚合表 `agg_minute` 保留天数 |
| `retention_days.hour` | — | — | `30` | 小时聚合表 `agg_hour` 保留天数 |
| `retention_days.day` | — | — | `365` | 天聚合表 `agg_day` 保留天数 |
| `backup.enabled` | — | `MONITOR_BACKUP_ENABLED` | `false` | 是否启用定时 SQLite 备份（支持 `1`/`true` 等布尔值） |
| `backup.cron` | `-backup-cron` | `MONITOR_BACKUP_CRON` | `"0 3 * * *"` | 备份 cron 表达式（5 字段，本地时区；支持 `@daily` / `@hourly` 等描述符） |
| `backup.dir` | `-backup-dir` | `MONITOR_BACKUP_DIR` | `""` | 备份目录；留空默认 `<db_path 所在目录>/backup` |
| `backup.keep_days` | — | `MONITOR_BACKUP_KEEP_DAYS` | `7` | 备份保留天数，`0` 表示不按天数清理 |
| `backup.keep_files` | — | `MONITOR_BACKUP_KEEP_FILES` | `0` | 最多保留最近 N 份备份，`0` 表示不按份数清理（与 `keep_days` 同时生效） |
| `device_aliases` | — | — | `{}` | 可选 IP → 设备名静态映射，例如 `{"192.168.1.10": "主工作站"}`；`dim_devices.device_name` 为空时按此兜底，两者都没有则不返回设备名（前端仅显示 IP） |

### 完整配置示例（`config.example.json`）

```json
{
  "listen_addr": "0.0.0.0:18080",
  "base_path": "",
  "mihomo_api": "http://127.0.0.1:9090",
  "mihomo_unix_socket": "",
  "mihomo_secret": "",
  "db_path": "./data/mihomo_monitor.db",
  "poll_interval_ms": 1000,
  "flush_interval_sec": 5,
  "meta_interval_sec": 10,
  "cache_size_kb": 65536,
  "mmap_size_mb": 256,
  "retention_days": {
    "sessions": 1,
    "minute": 3,
    "hour": 30,
    "day": 365
  },
  "backup": {
    "enabled": false,
    "cron": "0 3 * * *",
    "dir": "",
    "keep_days": 7,
    "keep_files": 0
  },
  "device_aliases": {
    "192.168.1.10": "主工作站",
    "192.168.1.20": "iPhone",
    "192.168.1.30": "客厅电视"
  }
}
```

## 子路径部署（如 `/sub`）

前端已全部使用相对路径（`./api/...`）请求接口，因此支持以下两种反向代理方式，任选其一即可：

### 方式一：保留 `/sub` 前缀转发（推荐）

在 `config.json` 中设置 `"base_path": "/sub"`（或启动参数 `-base-path /sub`），程序会自动处理 `/sub` → `/sub/` 的 301 重定向并将页面和 API 挂载在 `/sub/` 下。

**Nginx 配置：**

```nginx
location = /sub {
    return 301 /sub/;
}

location /sub/ {
    proxy_pass http://127.0.0.1:18080;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

**Caddy 配置：**

```caddyfile
handle /sub* {
    reverse_proxy 127.0.0.1:18080
}
```

### 方式二：反向代理剥离 `/sub` 前缀

在 `config.json` 中保持 `"base_path": ""`，Nginx 的 `proxy_pass` 末尾加 `/` 剥离前缀：

```nginx
location = /sub {
    return 301 /sub/;
}

location /sub/ {
    proxy_pass http://127.0.0.1:18080/;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

## HTTP 接口一览

当配置 `base_path: "/sub"` 时，以下路径均自动挂载在 `/sub` 前缀下。`range` 支持 `10m / 30m / 1h / 3h / 1d / today / yesterday / 3d / 7d / 30d / custom`（默认 `1d`）；`custom` 需同时传 `start` 与 `end`（Unix 秒）。`hide_direct`、`group_domain` 取值为 `0` 或 `1`。

| 路径 | 方法 | 说明 |
| --- | --- | --- |
| `/api/health` | GET | 健康检查，返回 `status` 与 mihomo `online` 状态 |
| `/api/overview` | GET | 返回概览数据（内核状态、代理/直连占比、协议分布、自适应曲线点位）；支持 `range`、`start`、`end`、`hide_direct` |
| `/api/ranking` | GET | 一级排行；支持 `range`、`start`、`end`、`tab=devices\|hosts\|nodes\|rules`、`q`、`hide_direct`、`group_domain`、`limit`（默认 50） |
| `/api/drilldown` | GET | 二级命中分布；支持 `range`、`start`、`end`、`primary_tab`、`primary_key`、`secondary_tab`、`q`、`hide_direct`、`group_domain`、`limit`（默认 50） |
| `/api/sessions` | GET | 连接明细列表（默认保留 1 天）；支持按 `device` / `host` / `node` / `rule` 筛选，以及 `range`、`start`、`end`、`hide_direct`、`group_domain`、`limit`（默认 80） |

## 前端配置项说明

在页面右上角点击 **配置** 即可切换以下仅影响展示层的选项（存储于浏览器 `localStorage`，不修改后端数据库）：

- **隐藏直连（DIRECT）**：隐藏直连流量，仅展示代理流量统计；后台采集与历史落库仍保持全量。
- **域名归并**：将子域名归并为主域名展示（例如合并同一主域名下的 CDN 子域名）。
- **自动刷新间隔**：页面数据自动刷新周期，默认 10 秒，范围 3–3600 秒，同样保存在浏览器本地。

## 致谢与参考

- [zhf883680/clash-traffic-monitor](https://github.com/zhf883680/clash-traffic-monitor)：轻量、单二进制、面向 Clash / mihomo 的流量监控交互思路参考；本项目在其基础上采用无地图 / 无 GeoIP MMDB 方案，并提供三栏钻取、子路径部署与字典化分层聚合存储。
- [gorilla/websocket](https://github.com/gorilla/websocket)：mihomo `/connections` WebSocket 采集。
- [modernc.org/sqlite](https://gitlab.com/cznic/sqlite)：纯 Go SQLite 驱动，支持免 CGO 静态编译。
