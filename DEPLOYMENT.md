# mihomo-monitor 部署文档（无地图 · 三栏钻取版）

本版本参考 `zhf883680/clash-traffic-monitor` 的轻量交互思路，**移除世界地图与 GeoIP MMDB 依赖**，采用 **纯只读 + 顶部概览条 + 三栏钻取（一级排行 → 二级流量 → 连接明细）+ 域名归并 + 隐藏直连**，同时保留 **维度字典化 + `WITHOUT ROWID` + 5/10 秒批量刷盘 + 分层 TTL** 存储架构。

> 本项目仅依赖 `github.com/gorilla/websocket` 和纯 Go `modernc.org/sqlite`，**无需 CGO、无需外部 CDN、无需 MMDB 文件**，单二进制即可部署到 OpenWrt / Linux / macOS / Windows。

---

## 1. 编译构建

```bash
cd mihomo-monitor
go mod tidy
make build               # 本机编译 -> ./dist/mihomo-monitor

# 交叉编译
make build-linux-amd64
make build-linux-arm64
make build-linux-mipsle
```

---

## 2. 配置说明（`config.json`）

```json
{
  "listen_addr": "0.0.0.0:18080",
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
    "192.168.1.20": "iPhone"
  }
}
```

- `mihomo_unix_socket`：填写后优先走 Unix Socket（例如 `/var/run/nikki/api.sock`）。
- `flush_interval_sec`：默认 `5` 秒（OpenWrt 闪存环境可调为 `10` 秒）。
- `retention_days`：会话明细 `1` 天、分钟 `3` 天、小时 `30` 天、天 `365` 天。
- **后台维护**：每 5 分钟自动执行一次轻量 `PRAGMA wal_checkpoint(PASSIVE)` 控制 WAL 体积，每小时执行一次分层 TTL 清理与 `PRAGMA optimize`。
- **定时备份**：`backup.enabled=true` 时按 `backup.cron` 执行 `VACUUM INTO` 一致性快照到 `backup.dir`（默认数据库目录下 `backup/`），保留策略由 `keep_days` / `keep_files` 控制；如使用 Docker，请确保数据卷覆盖备份目录（默认位于挂载的 `/data/backup` 下）。

---

## 3. Linux systemd / OpenWrt 部署

### systemd

```bash
sudo mkdir -p /opt/mihomo-monitor/data
sudo cp dist/mihomo-monitor-linux-amd64 /opt/mihomo-monitor/mihomo-monitor
sudo cp config.example.json /opt/mihomo-monitor/config.json
sudo chmod +x /opt/mihomo-monitor/mihomo-monitor
```

创建 `/etc/systemd/system/mihomo-monitor.service`：

```ini
[Unit]
Description=mihomo-monitor read-only traffic dashboard
After=network.target

[Service]
Type=simple
WorkingDirectory=/opt/mihomo-monitor
ExecStart=/opt/mihomo-monitor/mihomo-monitor -config /opt/mihomo-monitor/config.json
Restart=on-failure
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now mihomo-monitor
```

### OpenWrt（procd）

创建 `/etc/init.d/mihomo-monitor`：

```sh
#!/bin/sh /etc/rc.common
USE_PROCD=1
START=99
STOP=10

start_service() {
    procd_open_instance
    procd_set_param command /opt/mihomo-monitor/mihomo-monitor -config /opt/mihomo-monitor/config.json
    procd_set_param respawn
    procd_set_param stdout 1
    procd_set_param stderr 1
    procd_close_instance
}
```

```sh
chmod +x /etc/init.d/mihomo-monitor
/etc/init.d/mihomo-monitor enable
/etc/init.d/mihomo-monitor start
```

---

## 4. 只读 HTTP API

- `GET /api/health`
- `GET /api/overview?range=24h|7d|30d|90d&hide_direct=0|1`
- `GET /api/ranking?range=...&tab=devices|hosts|nodes|rules&q=&hide_direct=0|1&group_domain=0|1&limit=50`
- `GET /api/drilldown?range=...&primary_tab=...&primary_key=...&secondary_tab=...&q=&hide_direct=0|1&group_domain=0|1&limit=50`
- `GET /api/sessions?device=&host=&node=&rule=&hide_direct=0|1&group_domain=0|1&limit=80`
