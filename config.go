package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config 保存应用运行参数。
type Config struct {
	ListenAddr       string            `json:"listen_addr"`        // HTTP 仪表盘监听地址，例如 "0.0.0.0:18080"
	BasePath         string            `json:"base_path"`          // 可选子路径前缀，例如 "/sub"；留空表示挂载在根路径 "/"
	MihomoAPI        string            `json:"mihomo_api"`         // TCP 地址，例如 "http://127.0.0.1:9090"
	MihomoUnixSocket string            `json:"mihomo_unix_socket"` // 可选 Unix Domain Socket，例如 "/var/run/nikki/api.sock"
	MihomoSecret     string            `json:"mihomo_secret"`      // mihomo external-controller secret
	DBPath           string            `json:"db_path"`            // SQLite 文件路径
	PollIntervalMs   int               `json:"poll_interval_ms"`   // WebSocket /connections?interval=xxx，默认 1000ms
	FlushIntervalSec int               `json:"flush_interval_sec"` // 批量写入 SQLite 周期，默认 5 秒（可设 10）
	MetaIntervalSec  int               `json:"meta_interval_sec"`  // 拉取 /configs /memory /proxies /rules 周期，默认 10 秒
	CacheSizeKB      int               `json:"cache_size_kb"`      // SQLite 页缓存（KB），默认 65536 (64MB)；小内存路由器可调 16384
	MmapSizeMB       int               `json:"mmap_size_mb"`       // SQLite mmap 大小（MB），默认 256
	RetentionDays    RetentionConfig   `json:"retention_days"`     // 分层 TTL 保留天数
	Backup           BackupConfig      `json:"backup"`             // SQLite 定时备份
	DeviceAliases    map[string]string `json:"device_aliases"`     // 可选：IP -> 设备名称静态映射
}

type RetentionConfig struct {
	Sessions int `json:"sessions"` // 活跃连接/会话明细保留天数，默认 1
	Minute   int `json:"minute"`   // 分钟聚合表保留天数，默认 3
	Hour     int `json:"hour"`     // 小时聚合表保留天数，默认 30
	Day      int `json:"day"`      // 天聚合表保留天数，默认 365
}

type BackupConfig struct {
	Enabled   bool   `json:"enabled"`    // 是否启用定时备份，默认 false
	Cron      string `json:"cron"`       // 5 字段 cron 表达式（本地时区），默认 "0 3 * * *"
	Dir       string `json:"dir"`        // 备份目录，留空默认 <db_path 所在目录>/backup
	KeepDays  int    `json:"keep_days"`  // 备份保留天数，0 表示不按天数清理；默认 7
	KeepFiles int    `json:"keep_files"` // 最多保留最近 N 份备份，0 表示不按份数清理；默认 0
}

func defaultConfig() Config {
	return Config{
		ListenAddr:       "0.0.0.0:18080",
		BasePath:         "",
		MihomoAPI:        "http://127.0.0.1:9090",
		MihomoUnixSocket: "",
		MihomoSecret:     "",
		DBPath:           "./data/mihomo_monitor.db",
		PollIntervalMs:   1000,
		FlushIntervalSec: 5,
		MetaIntervalSec:  10,
		CacheSizeKB:      65536,
		MmapSizeMB:       256,
		RetentionDays: RetentionConfig{
			Sessions: 1,
			Minute:   3,
			Hour:     30,
			Day:      365,
		},
		Backup: BackupConfig{
			Enabled:   false,
			Cron:      "0 3 * * *",
			Dir:       "",
			KeepDays:  7,
			KeepFiles: 0,
		},
		DeviceAliases: map[string]string{},
	}
}

func normalizeBasePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimRight(p, "/")
	return p
}

func loadConfig() (Config, error) {
	cfg := defaultConfig()

	configPath := flag.String("config", "", "JSON 配置文件路径（可选）")
	listen := flag.String("listen", "", "覆盖 listen_addr")
	basePath := flag.String("base-path", "", "覆盖 base_path（例如 /sub）")
	apiURL := flag.String("mihomo-api", "", "覆盖 mihomo_api")
	unixSock := flag.String("mihomo-unix", "", "覆盖 mihomo_unix_socket")
	secret := flag.String("secret", "", "覆盖 mihomo_secret（建议用环境变量 MIHOMO_SECRET）")
	dbPath := flag.String("db", "", "覆盖 db_path")
	flushSec := flag.Int("flush", 0, "覆盖 flush_interval_sec（5 或 10）")
	backupCron := flag.String("backup-cron", "", "覆盖 backup.cron")
	backupDir := flag.String("backup-dir", "", "覆盖 backup.dir")
	flag.Parse()

	if *configPath != "" {
		raw, err := os.ReadFile(*configPath)
		if err != nil {
			return cfg, fmt.Errorf("读取配置文件失败: %w", err)
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return cfg, fmt.Errorf("解析配置文件失败: %w", err)
		}
	}

	if v := os.Getenv("MIHOMO_API"); v != "" {
		cfg.MihomoAPI = v
	}
	if v := os.Getenv("MIHOMO_UNIX_SOCKET"); v != "" {
		cfg.MihomoUnixSocket = v
	}
	if v := os.Getenv("MIHOMO_SECRET"); v != "" {
		cfg.MihomoSecret = v
	}
	if v := os.Getenv("MONITOR_LISTEN"); v != "" {
		cfg.ListenAddr = v
	}
	if v := os.Getenv("MONITOR_BASE_PATH"); v != "" {
		cfg.BasePath = v
	}
	if v := os.Getenv("MONITOR_DB"); v != "" {
		cfg.DBPath = v
	}
	if v := os.Getenv("MONITOR_BACKUP_ENABLED"); v != "" {
		if enabled, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			cfg.Backup.Enabled = enabled
		}
	}
	if v := os.Getenv("MONITOR_BACKUP_CRON"); v != "" {
		cfg.Backup.Cron = v
	}
	if v := os.Getenv("MONITOR_BACKUP_DIR"); v != "" {
		cfg.Backup.Dir = v
	}
	if v := os.Getenv("MONITOR_BACKUP_KEEP_DAYS"); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			cfg.Backup.KeepDays = n
		}
	}
	if v := os.Getenv("MONITOR_BACKUP_KEEP_FILES"); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			cfg.Backup.KeepFiles = n
		}
	}

	if *listen != "" {
		cfg.ListenAddr = *listen
	}
	if *basePath != "" {
		cfg.BasePath = *basePath
	}
	if *apiURL != "" {
		cfg.MihomoAPI = *apiURL
	}
	if *unixSock != "" {
		cfg.MihomoUnixSocket = *unixSock
	}
	if *secret != "" {
		cfg.MihomoSecret = *secret
	}
	if *dbPath != "" {
		cfg.DBPath = *dbPath
	}
	if *flushSec > 0 {
		cfg.FlushIntervalSec = *flushSec
	}
	if *backupCron != "" {
		cfg.Backup.Cron = *backupCron
	}
	if *backupDir != "" {
		cfg.Backup.Dir = *backupDir
	}

	cfg.BasePath = normalizeBasePath(cfg.BasePath)

	if cfg.PollIntervalMs < 200 {
		cfg.PollIntervalMs = 1000
	}
	if cfg.FlushIntervalSec < 1 {
		cfg.FlushIntervalSec = 5
	}
	if cfg.MetaIntervalSec < 2 {
		cfg.MetaIntervalSec = 10
	}
	if cfg.CacheSizeKB <= 0 {
		cfg.CacheSizeKB = 16384
	}
	if cfg.MmapSizeMB < 0 {
		cfg.MmapSizeMB = 0
	}
	if cfg.RetentionDays.Sessions <= 0 {
		cfg.RetentionDays.Sessions = 1
	}
	if cfg.RetentionDays.Minute <= 0 {
		cfg.RetentionDays.Minute = 3
	}
	if cfg.RetentionDays.Hour <= 0 {
		cfg.RetentionDays.Hour = 30
	}
	if cfg.RetentionDays.Day <= 0 {
		cfg.RetentionDays.Day = 365
	}
	if cfg.Backup.Cron == "" {
		cfg.Backup.Cron = "0 3 * * *"
	}
	if cfg.Backup.KeepDays < 0 {
		cfg.Backup.KeepDays = 0
	}
	if cfg.Backup.KeepFiles < 0 {
		cfg.Backup.KeepFiles = 0
	}
	if strings.TrimSpace(cfg.Backup.Dir) == "" {
		cfg.Backup.Dir = filepath.Join(filepath.Dir(cfg.DBPath), "backup")
	}
	if cfg.DeviceAliases == nil {
		cfg.DeviceAliases = map[string]string{}
	}

	return cfg, nil
}

func (c Config) flushDuration() time.Duration { return time.Duration(c.FlushIntervalSec) * time.Second }
func (c Config) metaDuration() time.Duration  { return time.Duration(c.MetaIntervalSec) * time.Second }
