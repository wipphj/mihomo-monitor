# mihomo-monitor

面向本地 **mihomo**（Clash Meta / Nikki tproxy）的纯只读、高性能流量监控与钻取工具。单一 Go 二进制文件内置前端与 SQLite 存储，零外部 CDN 依赖、无地图、无 GeoIP MMDB。

## 核心特性

- **纯只读采集**：通过 WebSocket `/connections?interval=1000` 实时采集增量流量（首次快照仅建立基线，重启不产生尖峰），不对 mihomo 发起任何控制或切节点操作。
- **自适应流量曲线**：根据查询时间范围自动缩放聚合步长（`10m/30m/1h/3h` → 每 1 分钟，`1d` → 每 5 分钟 / 288 点，`3d` → 每 30 分钟，`7d` → 每 1 小时，`30d` → 每 4 小时，`custom` → 自动均匀切分，最高 300 点），支持悬停十字准星查看明细。
- **三栏钻取 UI**：一级排行（设备 / 域名 / 代理 / 规则）→ 二级命中分布 → 连接明细（`细节 / 汇总` 可切换），支持 `近 10 分钟 / 30 分钟 / 1 小时 / 3 小时 / 1 天 / 今天 / 昨天 / 3 天 / 7 天 / 30 天 / 自定义` 时间范围查询，并在自定义面板提供「近 1 小时 / 今天 / 昨天」快捷按钮。
- **独立配置页**：顶部点击 **配置** 进入，集中管理 `隐藏直连（DIRECT）` 与 `域名归并` 开关（保存于浏览器本地 `localStorage`，切换即生效，不影响后台全量采集与落库）。
- **子路径部署**：支持直接部署在 `/sub` 等域名子路径下，兼容反向代理 **保留前缀** 与 **剥离前缀** 两种模式。
- **字典化存储 + 分层 TTL**：SQLite WAL 模式 + 整型字典表（`dim_devices` / `dim_hosts` / `dim_nodes` / `dim_rules`）+ `WITHOUT ROWID` 聚簇聚合表 + 定时批量刷盘（默认 5 秒）+ 每 5 分钟轻量 `WAL checkpoint` + 分层自动清理（会话 1 天 / 分钟 3 天 / 小时 30 天 / 天 365 天）。

## 编译与运行

本项目使用纯 Go SQLite 驱动（`modernc.org/sqlite`），支持 `CGO_ENABLED=0` 静态编译：

```bash
go mod tidy

# Linux amd64
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o mihomo-monitor .

# Linux arm64（软路由 / OpenWrt）
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o mihomo-monitor .

# Windows x86 (64-bit)
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64
go build -ldflags="-s -w" -o mihomo-monitor.exe .
```

PowerShell 编译 Windows x86：

```powershell
$env:CGO_ENABLED="0"; $env:GOOS="windows"; $env:GOARCH="amd64"
go build -ldflags="-s -w" -o mihomo-monitor.exe .
```

启动示例：

```bash
# 使用配置文件启动
./mihomo-monitor -config ./config.json

# Windows 运行
.\mihomo-monitor.exe -config .\config.json

# 命令行直接覆盖常用参数（含子路径 /sub）
./mihomo-monitor -listen 127.0.0.1:18080 -base-path /sub -mihomo-api http://127.0.0.1:9090 -secret your_secret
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
| `poll_interval_ms` | — | — | `1000` | WebSocket `/connections?interval=` 采集间隔（毫秒，最小 `200`） |
| `flush_interval_sec` | `-flush` | — | `5` | 内存聚合桶批量写入 SQLite 周期（秒，建议 `5` 或 `10`） |
| `meta_interval_sec` | — | — | `10` | 拉取 `/configs`、`/memory`、`/rules`、`/proxies` 状态周期（秒，最小 `2`） |
| `cache_size_kb` | — | — | `65536` | SQLite 页缓存大小（KB），默认 64MB；小内存路由器建议 `16384` |
| `mmap_size_mb` | — | — | `256` | SQLite `mmap_size` 大小（MB）；设为 `0` 可关闭 mmap |
| `retention_days.sessions` | — | — | `1` | 连接明细表 `conn_sessions` 保留天数 |
| `retention_days.minute` | — | — | `3` | 分钟聚合表 `agg_minute` 保留天数 |
| `retention_days.hour` | — | — | `30` | 小时聚合表 `agg_hour` 保留天数 |
| `retention_days.day` | — | — | `365` | 天聚合表 `agg_day` 保留天数 |
| `device_aliases` | — | — | `{}` | 可选 IP → 设备名静态映射，例如 `{"192.168.1.10": "主工作站"}` |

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

当配置 `base_path: "/sub"` 时，以下路径均自动挂载在 `/sub` 前缀下：

| 路径 | 方法 | 说明 |
| --- | --- | --- |
| `/api/health` | GET | 健康检查，返回 `status` 与 mihomo `online` 状态 |
| `/api/overview` | GET | 返回概览数据（内核状态、代理/直连占比、协议分布、自适应曲线点位） |
| `/api/ranking` | GET | 一级排行（`tab=devices\|hosts\|nodes\|rules`），支持搜索、`hide_direct`、`group_domain` |
| `/api/drilldown` | GET | 二级命中分布（`primary_tab` + `primary_key` → `secondary_tab`） |
| `/api/sessions` | GET | 连接明细列表（保留 1 天），支持按设备/域名/代理/规则筛选 |

## 前端配置项说明

在页面右上角点击 **配置** 即可切换以下仅影响展示层的选项（存储于浏览器 `localStorage`，不修改后端数据库）：

- **隐藏直连（DIRECT）**：隐藏直连流量，仅展示代理流量统计；后台采集与历史落库仍保持全量。
- **域名归并**：将子域名归并为主域名展示（例如合并同一主域名下的 CDN 子域名）。
- **自动刷新间隔**：页面数据自动刷新周期，默认 10 秒，最小 3 秒，同样保存在浏览器本地。
