package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Store 封装读写分离的 SQLite 连接池与内存字典缓存。
type Store struct {
	writer        *sql.DB
	reader        *sql.DB
	dict          *DictCache
	deviceAliases map[string]string
}

type Options struct {
	DBPath        string
	CacheSizeKB   int
	MmapSizeMB    int
	DeviceAliases map[string]string
}

func Open(opts Options) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(opts.DBPath), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据库目录失败: %w", err)
	}

	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)", opts.DBPath)
	writer, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开写连接失败: %w", err)
	}
	// 严格单写连接，彻底消除并发写锁冲突
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)

	reader, err := sql.Open("sqlite", dsn+"&mode=ro")
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("打开读连接失败: %w", err)
	}
	reader.SetMaxOpenConns(4)
	reader.SetMaxIdleConns(4)

	if err := applyPragmas(writer, opts); err != nil {
		_ = writer.Close()
		_ = reader.Close()
		return nil, err
	}
	if err := initSchema(writer); err != nil {
		_ = writer.Close()
		_ = reader.Close()
		return nil, err
	}
	if err := applyPragmas(reader, opts); err != nil {
		_ = writer.Close()
		_ = reader.Close()
		return nil, err
	}

	dict := newDictCache(writer)
	if err := dict.Warmup(); err != nil {
		_ = writer.Close()
		_ = reader.Close()
		return nil, fmt.Errorf("预热字典缓存失败: %w", err)
	}

	aliases := make(map[string]string, len(opts.DeviceAliases))
	for k, v := range opts.DeviceAliases {
		aliases[k] = v
	}

	return &Store{
		writer:        writer,
		reader:        reader,
		dict:          dict,
		deviceAliases: aliases,
	}, nil
}

func (s *Store) Dict() *DictCache { return s.dict }

func (s *Store) Close() error {
	var err1, err2 error
	if s.reader != nil {
		err1 = s.reader.Close()
	}
	if s.writer != nil {
		_, _ = s.writer.Exec("PRAGMA optimize;")
		err2 = s.writer.Close()
	}
	if err2 != nil {
		return err2
	}
	return err1
}

func applyPragmas(db *sql.DB, opts Options) error {
	cacheKB := opts.CacheSizeKB
	if cacheKB <= 0 {
		cacheKB = 65536
	}
	mmapBytes := int64(opts.MmapSizeMB) * 1024 * 1024
	if mmapBytes < 0 {
		mmapBytes = 0
	}
	stmts := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA foreign_keys = OFF;",
		"PRAGMA busy_timeout = 5000;",
		fmt.Sprintf("PRAGMA cache_size = -%d;", cacheKB),
		fmt.Sprintf("PRAGMA mmap_size = %d;", mmapBytes),
		"PRAGMA temp_store = MEMORY;",
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			// 只读连接忽略 journal_mode 设置错误（已由写连接启用）
			continue
		}
	}
	return nil
}

func initSchema(db *sql.DB) error {
	ddl := `
CREATE TABLE IF NOT EXISTS dim_devices (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    src_ip      TEXT NOT NULL UNIQUE,
    device_name TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS dim_hosts (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    host         TEXT NOT NULL UNIQUE,
    app_category TEXT NOT NULL DEFAULT 'other'
);

CREATE TABLE IF NOT EXISTS dim_nodes (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    node_name TEXT NOT NULL UNIQUE,
    is_direct INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS dim_rules (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    rule_type    TEXT NOT NULL,
    rule_payload TEXT NOT NULL,
    UNIQUE(rule_type, rule_payload)
);

CREATE TABLE IF NOT EXISTS dim_geos (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    country_code TEXT NOT NULL UNIQUE,
    country_name TEXT NOT NULL DEFAULT '',
    lat          REAL NOT NULL DEFAULT 0,
    lon          REAL NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS conn_sessions (
    conn_id      TEXT PRIMARY KEY,
    start_ts     INTEGER NOT NULL,
    last_seen_ts INTEGER NOT NULL,
    device_id    INTEGER NOT NULL,
    host_id      INTEGER NOT NULL,
    node_id      INTEGER NOT NULL,
    rule_id      INTEGER NOT NULL,
    geo_id       INTEGER NOT NULL,
    proto_id     INTEGER NOT NULL,
    upload       INTEGER NOT NULL,
    download     INTEGER NOT NULL,
    is_closed    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_sessions_last_seen ON conn_sessions(last_seen_ts DESC);
CREATE INDEX IF NOT EXISTS idx_sessions_node_ts   ON conn_sessions(node_id, last_seen_ts DESC);
CREATE INDEX IF NOT EXISTS idx_sessions_device_ts ON conn_sessions(device_id, last_seen_ts DESC);
CREATE INDEX IF NOT EXISTS idx_sessions_host_ts   ON conn_sessions(host_id, last_seen_ts DESC);
CREATE INDEX IF NOT EXISTS idx_sessions_rule_ts   ON conn_sessions(rule_id, last_seen_ts DESC);

CREATE TABLE IF NOT EXISTS agg_minute (
    bucket_min INTEGER NOT NULL,
    device_id  INTEGER NOT NULL,
    host_id    INTEGER NOT NULL,
    node_id    INTEGER NOT NULL,
    rule_id    INTEGER NOT NULL,
    geo_id     INTEGER NOT NULL,
    proto_id   INTEGER NOT NULL,
    upload     INTEGER NOT NULL DEFAULT 0,
    download   INTEGER NOT NULL DEFAULT 0,
    conn_count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (bucket_min, device_id, host_id, node_id, rule_id, geo_id, proto_id)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS agg_hour (
    bucket_hour INTEGER NOT NULL,
    device_id   INTEGER NOT NULL,
    host_id     INTEGER NOT NULL,
    node_id     INTEGER NOT NULL,
    rule_id     INTEGER NOT NULL,
    geo_id      INTEGER NOT NULL,
    proto_id    INTEGER NOT NULL,
    upload      INTEGER NOT NULL DEFAULT 0,
    download    INTEGER NOT NULL DEFAULT 0,
    conn_count  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (bucket_hour, device_id, host_id, node_id, rule_id, geo_id, proto_id)
) WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS agg_day (
    bucket_day INTEGER NOT NULL,
    device_id  INTEGER NOT NULL,
    host_id    INTEGER NOT NULL,
    node_id    INTEGER NOT NULL,
    rule_id    INTEGER NOT NULL,
    geo_id     INTEGER NOT NULL,
    proto_id   INTEGER NOT NULL,
    upload     INTEGER NOT NULL DEFAULT 0,
    download   INTEGER NOT NULL DEFAULT 0,
    conn_count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (bucket_day, device_id, host_id, node_id, rule_id, geo_id, proto_id)
) WITHOUT ROWID;
`
	if _, err := db.Exec(ddl); err != nil {
		return fmt.Errorf("初始化表结构失败: %w", err)
	}
	return nil
}
