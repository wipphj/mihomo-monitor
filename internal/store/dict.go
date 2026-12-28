package store

import (
	"database/sql"
	"sync"

	"mihomo-monitor/internal/classifier"
)

// DictCache 维护各维度字符串到整型 ID 的内存缓存，避免热路径频繁查库。
type DictCache struct {
	mu      sync.RWMutex
	db      *sql.DB
	devices map[string]int64
	hosts   map[string]int64
	nodes   map[string]int64
	rules   map[ruleKey]int64
	geos    map[string]int64
}

type ruleKey struct {
	ruleType string
	payload  string
}

func newDictCache(db *sql.DB) *DictCache {
	return &DictCache{
		db:      db,
		devices: make(map[string]int64, 64),
		hosts:   make(map[string]int64, 1024),
		nodes:   make(map[string]int64, 128),
		rules:   make(map[ruleKey]int64, 256),
		geos:    make(map[string]int64, 64),
	}
}

func (d *DictCache) Warmup() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if err := loadPair(d.db, "SELECT id, src_ip FROM dim_devices", func(id int64, k string) {
		d.devices[k] = id
	}); err != nil {
		return err
	}
	if err := loadPair(d.db, "SELECT id, host FROM dim_hosts", func(id int64, k string) {
		d.hosts[k] = id
	}); err != nil {
		return err
	}
	if err := loadPair(d.db, "SELECT id, node_name FROM dim_nodes", func(id int64, k string) {
		d.nodes[k] = id
	}); err != nil {
		return err
	}
	if err := loadPair(d.db, "SELECT id, country_code FROM dim_geos", func(id int64, k string) {
		d.geos[k] = id
	}); err != nil {
		return err
	}

	rows, err := d.db.Query("SELECT id, rule_type, rule_payload FROM dim_rules")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var rt, rp string
		if err := rows.Scan(&id, &rt, &rp); err != nil {
			return err
		}
		d.rules[ruleKey{rt, rp}] = id
	}
	return rows.Err()
}

func loadPair(db *sql.DB, q string, fn func(int64, string)) error {
	rows, err := db.Query(q)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var k string
		if err := rows.Scan(&id, &k); err != nil {
			return err
		}
		fn(id, k)
	}
	return rows.Err()
}

func (d *DictCache) DeviceID(srcIP, alias string) (int64, error) {
	if srcIP == "" {
		srcIP = "unknown"
	}
	d.mu.RLock()
	if id, ok := d.devices[srcIP]; ok {
		d.mu.RUnlock()
		return id, nil
	}
	d.mu.RUnlock()

	d.mu.Lock()
	defer d.mu.Unlock()
	if id, ok := d.devices[srcIP]; ok {
		return id, nil
	}
	_, err := d.db.Exec(
		`INSERT INTO dim_devices(src_ip, device_name) VALUES(?, ?)
		 ON CONFLICT(src_ip) DO UPDATE SET device_name = CASE WHEN excluded.device_name != '' THEN excluded.device_name ELSE device_name END`,
		srcIP, alias,
	)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := d.db.QueryRow("SELECT id FROM dim_devices WHERE src_ip = ?", srcIP).Scan(&id); err != nil {
		return 0, err
	}
	d.devices[srcIP] = id
	return id, nil
}

func (d *DictCache) HostID(host, appCategory string) (int64, error) {
	if host == "" {
		host = "unknown"
	}
	d.mu.RLock()
	if id, ok := d.hosts[host]; ok {
		d.mu.RUnlock()
		return id, nil
	}
	d.mu.RUnlock()

	d.mu.Lock()
	defer d.mu.Unlock()
	if id, ok := d.hosts[host]; ok {
		return id, nil
	}
	_, err := d.db.Exec(
		`INSERT OR IGNORE INTO dim_hosts(host, app_category) VALUES(?, ?)`,
		host, appCategory,
	)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := d.db.QueryRow("SELECT id FROM dim_hosts WHERE host = ?", host).Scan(&id); err != nil {
		return 0, err
	}
	d.hosts[host] = id
	return id, nil
}

func (d *DictCache) NodeID(nodeName string, isDirect bool) (int64, error) {
	if nodeName == "" {
		nodeName = "UNKNOWN"
	}
	d.mu.RLock()
	if id, ok := d.nodes[nodeName]; ok {
		d.mu.RUnlock()
		return id, nil
	}
	d.mu.RUnlock()

	d.mu.Lock()
	defer d.mu.Unlock()
	if id, ok := d.nodes[nodeName]; ok {
		return id, nil
	}
	dir := 0
	if isDirect {
		dir = 1
	}
	_, err := d.db.Exec(
		`INSERT OR IGNORE INTO dim_nodes(node_name, is_direct) VALUES(?, ?)`,
		nodeName, dir,
	)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := d.db.QueryRow("SELECT id FROM dim_nodes WHERE node_name = ?", nodeName).Scan(&id); err != nil {
		return 0, err
	}
	d.nodes[nodeName] = id
	return id, nil
}

func (d *DictCache) RuleID(ruleType, payload string) (int64, error) {
	if ruleType == "" {
		ruleType = "Unknown"
	}
	k := ruleKey{ruleType: ruleType, payload: payload}
	d.mu.RLock()
	if id, ok := d.rules[k]; ok {
		d.mu.RUnlock()
		return id, nil
	}
	d.mu.RUnlock()

	d.mu.Lock()
	defer d.mu.Unlock()
	if id, ok := d.rules[k]; ok {
		return id, nil
	}
	_, err := d.db.Exec(
		`INSERT OR IGNORE INTO dim_rules(rule_type, rule_payload) VALUES(?, ?)`,
		ruleType, payload,
	)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := d.db.QueryRow(
		"SELECT id FROM dim_rules WHERE rule_type = ? AND rule_payload = ?",
		ruleType, payload,
	).Scan(&id); err != nil {
		return 0, err
	}
	d.rules[k] = id
	return id, nil
}

func (d *DictCache) GeoID(info classifier.GeoInfo) (int64, error) {
	code := info.Code
	if code == "" {
		code = "XX"
	}
	d.mu.RLock()
	if id, ok := d.geos[code]; ok {
		d.mu.RUnlock()
		return id, nil
	}
	d.mu.RUnlock()

	d.mu.Lock()
	defer d.mu.Unlock()
	if id, ok := d.geos[code]; ok {
		return id, nil
	}
	_, err := d.db.Exec(
		`INSERT OR IGNORE INTO dim_geos(country_code, country_name, lat, lon) VALUES(?, ?, ?, ?)`,
		info.Code, info.Name, info.Lat, info.Lon,
	)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := d.db.QueryRow("SELECT id FROM dim_geos WHERE country_code = ?", code).Scan(&id); err != nil {
		return 0, err
	}
	d.geos[code] = id
	return id, nil
}
