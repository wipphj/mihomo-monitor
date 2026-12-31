package store

import (
	"database/sql"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"mihomo-monitor/internal/classifier"
)

// RangeSpec 描述前端传入的时间窗口与路由后的底层表名。
type RangeSpec struct {
	Key    string
	Label  string
	Table  string
	Col    string
	Start  int64
	End    int64
	Step   int64 // 曲线图分桶秒数
	Points int   // 曲线图目标点数
}

// ResolveRangeParams 支持预设（10m/30m/1h/3h/1d/3d/7d/30d）和自定义 start/end Unix 秒。
func ResolveRangeParams(key string, startSec, endSec int64) RangeSpec {
	now := time.Now()
	nowUnix := now.Unix()
	k := strings.ToLower(strings.TrimSpace(key))

	if k == "custom" && startSec > 0 && endSec > startSec {
		span := endSec - startSec
		var table, col string
		switch {
		case span <= 3*86400:
			table, col = "agg_minute", "bucket_min"
		case span <= 30*86400:
			table, col = "agg_hour", "bucket_hour"
		default:
			table, col = "agg_day", "bucket_day"
		}
		step := pickCurveStep(span)
		pts := int(span/step) + 1
		if pts < 2 {
			pts = 2
		}
		if pts > 300 {
			step = span / 240
			if step < 60 {
				step = 60
			}
			pts = int(span/step) + 1
		}
		return RangeSpec{
			Key:    "custom",
			Label:  "自定义",
			Table:  table,
			Col:    col,
			Start:  startSec,
			End:    endSec,
			Step:   step,
			Points: pts,
		}
	}

	switch k {
	case "today":
		y, mo, d := now.Date()
		start := time.Date(y, mo, d, 0, 0, 0, 0, now.Location()).Unix()
		step := int64(300)
		pts := int((nowUnix-start)/step) + 1
		if pts < 2 {
			pts = 2
		}
		return RangeSpec{Key: "today", Label: "今天", Table: "agg_minute", Col: "bucket_min", Start: start, End: nowUnix, Step: step, Points: pts}
	case "yesterday":
		y, mo, d := now.Date()
		midnight := time.Date(y, mo, d, 0, 0, 0, 0, now.Location())
		start := midnight.AddDate(0, 0, -1).Unix()
		end := midnight.Unix()
		return RangeSpec{Key: "yesterday", Label: "昨天", Table: "agg_minute", Col: "bucket_min", Start: start, End: end, Step: 300, Points: 289}
	case "10m":
		return RangeSpec{Key: "10m", Label: "近 10 分钟", Table: "agg_minute", Col: "bucket_min", Start: now.Add(-10 * time.Minute).Unix(), End: nowUnix, Step: 60, Points: 10}
	case "30m":
		return RangeSpec{Key: "30m", Label: "近 30 分钟", Table: "agg_minute", Col: "bucket_min", Start: now.Add(-30 * time.Minute).Unix(), End: nowUnix, Step: 60, Points: 30}
	case "1h":
		return RangeSpec{Key: "1h", Label: "近 1 小时", Table: "agg_minute", Col: "bucket_min", Start: now.Add(-1 * time.Hour).Unix(), End: nowUnix, Step: 60, Points: 60}
	case "3h":
		return RangeSpec{Key: "3h", Label: "近 3 小时", Table: "agg_minute", Col: "bucket_min", Start: now.Add(-3 * time.Hour).Unix(), End: nowUnix, Step: 60, Points: 180}
	case "3d":
		return RangeSpec{Key: "3d", Label: "近 3 天", Table: "agg_minute", Col: "bucket_min", Start: now.Add(-3 * 24 * time.Hour).Unix(), End: nowUnix, Step: 1800, Points: 144}
	case "7d":
		return RangeSpec{Key: "7d", Label: "近 7 天", Table: "agg_hour", Col: "bucket_hour", Start: now.Add(-7 * 24 * time.Hour).Unix(), End: nowUnix, Step: 3600, Points: 168}
	case "30d":
		return RangeSpec{Key: "30d", Label: "近 30 天", Table: "agg_hour", Col: "bucket_hour", Start: now.Add(-30 * 24 * time.Hour).Unix(), End: nowUnix, Step: 14400, Points: 180}
	default: // 1d / 24h -> 每 5 分钟聚合，288 个细腻数据点
		return RangeSpec{Key: "1d", Label: "近 1 天", Table: "agg_minute", Col: "bucket_min", Start: now.Add(-24 * time.Hour).Unix(), End: nowUnix, Step: 300, Points: 288}
	}
}

func pickCurveStep(spanSec int64) int64 {
	// 目标将任意自定义时间段均匀切分为约 120~240 个数据点
	target := spanSec / 180
	switch {
	case target <= 60:
		return 60
	case target <= 120:
		return 120
	case target <= 300:
		return 300
	case target <= 900:
		return 900
	case target <= 1800:
		return 1800
	case target <= 3600:
		return 3600
	case target <= 14400:
		return 14400
	default:
		return 86400
	}
}

type TrafficSplit struct {
	DirectBytes    int64   `json:"direct_bytes"`
	ProxyBytes     int64   `json:"proxy_bytes"`
	TotalBytes     int64   `json:"total_bytes"`
	ProxyRatio     float64 `json:"proxy_ratio"`
	UploadBytes    int64   `json:"upload_bytes"`
	DownBytes      int64   `json:"download_bytes"`
	ProxyUpBytes   int64   `json:"proxy_upload_bytes"`
	ProxyDownBytes int64   `json:"proxy_download_bytes"`
	Conns          int64   `json:"conns"`
}

type TrendPoint struct {
	TS          int64 `json:"ts"`
	DirectBytes int64 `json:"direct_bytes"`
	ProxyBytes  int64 `json:"proxy_bytes"`
	UploadBytes int64 `json:"upload_bytes"`
	DownBytes   int64 `json:"download_bytes"`
	Conns       int64 `json:"conns"`
}

type ProtoStat struct {
	ID    uint8   `json:"id"`
	Label string  `json:"label"`
	Bytes int64   `json:"bytes"`
	Ratio float64 `json:"ratio"`
}

type RankingRow struct {
	Key       string  `json:"key"`
	Name      string  `json:"name"`
	SubLabel  string  `json:"sub_label"`
	IsDirect  bool    `json:"is_direct"`
	UpBytes   int64   `json:"up_bytes"`
	DownBytes int64   `json:"down_bytes"`
	Total     int64   `json:"total_bytes"`
	Ratio     float64 `json:"ratio"`
	Conns     int64   `json:"conns"`
}

type SessionView struct {
	ConnID     string `json:"conn_id"`
	StartTS    int64  `json:"start_ts"`
	LastSeenTS int64  `json:"last_seen_ts"`
	Device     string `json:"device"`
	Host       string `json:"host"`
	Node       string `json:"node"`
	Rule       string `json:"rule"`
	Proto      string `json:"proto"`
	Upload     int64  `json:"upload"`
	Download   int64  `json:"download"`
	IsClosed   bool   `json:"is_closed"`
}

func groupMainDomain(host string) string {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" || net.ParseIP(h) != nil {
		return h
	}
	parts := strings.Split(h, ".")
	if len(parts) <= 2 {
		return h
	}
	last2 := parts[len(parts)-2] + "." + parts[len(parts)-1]
	switch last2 {
	case "co.uk", "com.cn", "net.cn", "org.cn", "gov.cn", "co.jp", "com.hk", "com.tw", "com.sg":
		if len(parts) >= 3 {
			return parts[len(parts)-3] + "." + last2
		}
	}
	return last2
}

func (s *Store) QueryTrafficSplit(r RangeSpec) (TrafficSplit, error) {
	q := fmt.Sprintf(`
		SELECT
			COALESCE(SUM(CASE WHEN n.is_direct = 1 THEN a.upload + a.download ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN n.is_direct = 0 THEN a.upload + a.download ELSE 0 END), 0),
			COALESCE(SUM(a.upload), 0),
			COALESCE(SUM(a.download), 0),
			COALESCE(SUM(CASE WHEN n.is_direct = 0 THEN a.upload ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN n.is_direct = 0 THEN a.download ELSE 0 END), 0),
			COALESCE(SUM(a.conn_count), 0)
		FROM %s a
		JOIN dim_nodes n ON n.id = a.node_id
		WHERE a.%s >= ? AND a.%s <= ?`, r.Table, r.Col, r.Col)

	var out TrafficSplit
	if err := s.reader.QueryRow(q, r.Start, r.End).Scan(
		&out.DirectBytes, &out.ProxyBytes, &out.UploadBytes, &out.DownBytes,
		&out.ProxyUpBytes, &out.ProxyDownBytes, &out.Conns,
	); err != nil {
		return out, err
	}
	out.TotalBytes = out.DirectBytes + out.ProxyBytes
	if out.TotalBytes > 0 {
		out.ProxyRatio = float64(out.ProxyBytes) * 100 / float64(out.TotalBytes)
	}
	return out, nil
}

// QueryTrend 返回用于绘制平滑曲线图的时间序列分桶（自动补齐空桶）。
func (s *Store) QueryTrend(r RangeSpec, hideDirect bool) ([]TrendPoint, error) {
	stepSec := r.Step
	if stepSec <= 0 {
		stepSec = 60
	}

	table := r.Table
	col := r.Col
	if stepSec >= 86400 && r.Key == "30d" {
		table = "agg_day"
		col = "bucket_day"
	}

	var startBucket int64
	var points int
	if stepSec == 86400 && col == "bucket_day" {
		st := time.Unix(r.Start, 0).In(time.Local)
		en := time.Unix(r.End, 0).In(time.Local)
		startDay := time.Date(st.Year(), st.Month(), st.Day(), 0, 0, 0, 0, time.Local)
		endDay := time.Date(en.Year(), en.Month(), en.Day(), 0, 0, 0, 0, time.Local)
		startBucket = startDay.Unix()
		points = int(endDay.Sub(startDay).Hours()/24) + 1
		if points < 2 {
			points = 2
		}
		if points > 300 {
			points = 300
		}
	} else {
		startBucket = (r.Start / stepSec) * stepSec
		endBucket := (r.End / stepSec) * stepSec
		points = int((endBucket-startBucket)/stepSec) + 1
		if points < 2 {
			points = 2
		}
		if points > 300 {
			points = 300
		}
	}

	dirCond := ""
	if hideDirect {
		dirCond = " AND n.is_direct = 0"
	}

	var bucketExpr string
	if stepSec == 86400 && col == "bucket_day" {
		bucketExpr = "a." + col
	} else {
		bucketExpr = fmt.Sprintf("(a.%s / %d) * %d", col, stepSec, stepSec)
	}

	q := fmt.Sprintf(`
		SELECT
			%s AS b,
			COALESCE(SUM(CASE WHEN n.is_direct = 1 THEN a.upload + a.download ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN n.is_direct = 0 THEN a.upload + a.download ELSE 0 END), 0),
			COALESCE(SUM(a.upload), 0),
			COALESCE(SUM(a.download), 0),
			COALESCE(SUM(a.conn_count), 0)
		FROM %s a
		JOIN dim_nodes n ON n.id = a.node_id
		WHERE a.%s >= ? AND a.%s <= ?%s
		GROUP BY b
		ORDER BY b ASC`, bucketExpr, table, col, col, dirCond)

	rows, err := s.reader.Query(q, startBucket, r.End)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byTS := make(map[int64]TrendPoint, points)
	for rows.Next() {
		var p TrendPoint
		if err := rows.Scan(&p.TS, &p.DirectBytes, &p.ProxyBytes, &p.UploadBytes, &p.DownBytes, &p.Conns); err != nil {
			return nil, err
		}
		byTS[p.TS] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]TrendPoint, 0, points)
	for i := 0; i < points; i++ {
		var ts int64
		if stepSec == 86400 && col == "bucket_day" {
			ts = time.Unix(startBucket, 0).In(time.Local).AddDate(0, 0, i).Unix()
		} else {
			ts = startBucket + int64(i)*stepSec
		}
		if p, ok := byTS[ts]; ok {
			out = append(out, p)
		} else {
			out = append(out, TrendPoint{TS: ts})
		}
	}
	return out, nil
}

func (s *Store) QueryProtoStats(r RangeSpec, hideDirect bool) ([]ProtoStat, error) {
	dirCond := ""
	if hideDirect {
		dirCond = " AND n.is_direct = 0"
	}
	q := fmt.Sprintf(`
		SELECT a.proto_id, COALESCE(SUM(a.upload + a.download), 0) AS total
		FROM %s a
		JOIN dim_nodes n ON n.id = a.node_id
		WHERE a.%s >= ? AND a.%s <= ?%s
		GROUP BY a.proto_id`, r.Table, r.Col, r.Col, dirCond)

	rows, err := s.reader.Query(q, r.Start, r.End)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	totals := map[uint8]int64{}
	var grand int64
	for rows.Next() {
		var pid uint8
		var b int64
		if err := rows.Scan(&pid, &b); err != nil {
			return nil, err
		}
		totals[pid] = b
		grand += b
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	order := []uint8{classifier.ProtoTLS, classifier.ProtoQUIC, classifier.ProtoDNS, classifier.ProtoOther}
	out := make([]ProtoStat, 0, len(order))
	for _, id := range order {
		b := totals[id]
		var ratio float64
		if grand > 0 {
			ratio = float64(b) * 100 / float64(grand)
		}
		out = append(out, ProtoStat{ID: id, Label: classifier.ProtoLabel(id), Bytes: b, Ratio: ratio})
	}
	return out, nil
}

func (s *Store) QueryRanking(r RangeSpec, tab, filter string, hideDirect, groupDomain bool, limit int) ([]RankingRow, error) {
	return s.queryDimension(r, tab, "", "", filter, hideDirect, groupDomain, limit)
}

func (s *Store) QueryDrilldown(r RangeSpec, primaryTab, primaryKey, secondaryTab, filter string, hideDirect, groupDomain bool, limit int) ([]RankingRow, error) {
	return s.queryDimension(r, secondaryTab, primaryTab, primaryKey, filter, hideDirect, groupDomain, limit)
}

// CountHosts 返回当前时间区间内命中的域名总数（可选按搜索词过滤、隐藏直连、按主域名归并）。
func (s *Store) CountHosts(r RangeSpec, search string, hideDirect, groupDomain bool) (int, error) {
	search = strings.ToLower(strings.TrimSpace(search))
	where := []string{
		fmt.Sprintf("a.%s >= ?", r.Col),
		fmt.Sprintf("a.%s <= ?", r.Col),
	}
	args := []any{r.Start, r.End}
	joins := []string{"JOIN dim_hosts h ON h.id = a.host_id"}
	if hideDirect {
		joins = append(joins, "JOIN dim_nodes n ON n.id = a.node_id")
		where = append(where, "n.is_direct = 0")
	}
	if search != "" {
		where = append(where, "LOWER(h.host) LIKE ?")
		args = append(args, "%"+search+"%")
	}
	joinSQL := strings.Join(joins, "\n\t\t\t")
	whereSQL := strings.Join(where, " AND ")

	if !groupDomain {
		q := fmt.Sprintf(`
			SELECT COUNT(DISTINCT a.host_id)
			FROM %s a
			%s
			WHERE %s`, r.Table, joinSQL, whereSQL)
		var n int
		if err := s.reader.QueryRow(q, args...).Scan(&n); err != nil {
			return 0, err
		}
		return n, nil
	}

	q := fmt.Sprintf(`
		SELECT DISTINCT h.host
		FROM %s a
		%s
		WHERE %s`, r.Table, joinSQL, whereSQL)
	rows, err := s.reader.Query(q, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	seen := make(map[string]struct{})
	for rows.Next() {
		var host string
		if err := rows.Scan(&host); err != nil {
			return 0, err
		}
		seen[groupMainDomain(host)] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return len(seen), nil
}

// resolveDeviceName 优先使用 dim_devices.device_name，为空时回退到配置中的 device_aliases；
// 两者都没有则返回空字符串（不显示设备名称）。
func (s *Store) resolveDeviceName(srcIP, dbName string) string {
	if strings.TrimSpace(dbName) != "" {
		return dbName
	}
	if alias, ok := s.deviceAliases[srcIP]; ok && strings.TrimSpace(alias) != "" {
		return alias
	}
	return ""
}

func (s *Store) queryDimension(r RangeSpec, tab, filterTab, filterKey, search string, hideDirect, groupDomain bool, limit int) ([]RankingRow, error) {
	if limit <= 0 || limit > 300 {
		limit = 50
	}
	tab = strings.ToLower(strings.TrimSpace(tab))
	filterTab = strings.ToLower(strings.TrimSpace(filterTab))
	filterKey = strings.TrimSpace(filterKey)
	search = strings.ToLower(strings.TrimSpace(search))

	where := []string{
		fmt.Sprintf("a.%s >= ?", r.Col),
		fmt.Sprintf("a.%s <= ?", r.Col),
	}
	args := []any{r.Start, r.End}

	needDevices := tab == "devices" || filterTab == "devices"
	needHosts := tab == "hosts" || filterTab == "hosts"
	needNodes := true // 用于 is_direct 展示或过滤
	needRules := tab == "rules" || filterTab == "rules"

	if hideDirect {
		where = append(where, "n.is_direct = 0")
	}

	if filterTab != "" && filterKey != "" {
		switch filterTab {
		case "devices":
			where = append(where, "d.src_ip = ?")
			args = append(args, filterKey)
		case "hosts":
			if groupDomain && net.ParseIP(filterKey) == nil {
				where = append(where, "(h.host = ? OR h.host LIKE ?)")
				args = append(args, filterKey, "%."+filterKey)
			} else {
				where = append(where, "h.host = ?")
				args = append(args, filterKey)
			}
		case "nodes":
			where = append(where, "n.node_name = ?")
			args = append(args, filterKey)
		case "rules":
			where = append(where, "(CASE WHEN r.rule_payload != '' THEN r.rule_type || ' · ' || r.rule_payload ELSE r.rule_type END) = ?")
			args = append(args, filterKey)
		}
	}

	sqlLimit := limit
	if tab == "hosts" && groupDomain {
		sqlLimit = 2000
	}
	if tab == "devices" {
		// 设备名称兜底与搜索在 Go 侧完成，这里先取出全部设备再过滤/截断。
		sqlLimit = -1
	}

	var joins []string
	if needDevices {
		joins = append(joins, "JOIN dim_devices d ON d.id = a.device_id")
	}
	if needHosts {
		joins = append(joins, "JOIN dim_hosts h ON h.id = a.host_id")
	}
	if needNodes {
		joins = append(joins, "JOIN dim_nodes n ON n.id = a.node_id")
	}
	if needRules {
		joins = append(joins, "JOIN dim_rules r ON r.id = a.rule_id")
	}
	joinSQL := strings.Join(joins, "\n\t\t\t")

	var q string
	switch tab {
	case "rules":
		if search != "" {
			like := "%" + search + "%"
			where = append(where, "(LOWER(r.rule_type) LIKE ? OR LOWER(r.rule_payload) LIKE ?)")
			args = append(args, like, like)
		}
		q = fmt.Sprintf(`
			SELECT
				(CASE WHEN r.rule_payload != '' THEN r.rule_type || ' · ' || r.rule_payload ELSE r.rule_type END) AS k,
				(CASE WHEN r.rule_payload != '' THEN r.rule_type || ' · ' || r.rule_payload ELSE r.rule_type END) AS name,
				MAX(n.node_name) AS sub,
				MIN(n.is_direct) AS is_dir,
				COALESCE(SUM(a.upload), 0), COALESCE(SUM(a.download), 0),
				COALESCE(SUM(a.upload + a.download), 0) AS total,
				COALESCE(SUM(a.conn_count), 0)
			FROM %s a
			%s
			WHERE %s
			GROUP BY a.rule_id
			ORDER BY total DESC
			LIMIT ?`, r.Table, joinSQL, strings.Join(where, " AND "))

	case "nodes":
		if search != "" {
			where = append(where, "LOWER(n.node_name) LIKE ?")
			args = append(args, "%"+search+"%")
		}
		q = fmt.Sprintf(`
			SELECT
				n.node_name AS k,
				n.node_name AS name,
				CASE WHEN n.is_direct = 1 THEN '直连' ELSE '代理节点' END AS sub,
				n.is_direct AS is_dir,
				COALESCE(SUM(a.upload), 0), COALESCE(SUM(a.download), 0),
				COALESCE(SUM(a.upload + a.download), 0) AS total,
				COALESCE(SUM(a.conn_count), 0)
			FROM %s a
			%s
			WHERE %s
			GROUP BY a.node_id
			ORDER BY total DESC
			LIMIT ?`, r.Table, joinSQL, strings.Join(where, " AND "))

	case "devices":
		q = fmt.Sprintf(`
			SELECT
				d.src_ip AS k,
				COALESCE(d.device_name, '') AS name,
				d.src_ip AS sub,
				MIN(n.is_direct) AS is_dir,
				COALESCE(SUM(a.upload), 0), COALESCE(SUM(a.download), 0),
				COALESCE(SUM(a.upload + a.download), 0) AS total,
				COALESCE(SUM(a.conn_count), 0)
			FROM %s a
			%s
			WHERE %s
			GROUP BY a.device_id
			ORDER BY total DESC
			LIMIT ?`, r.Table, joinSQL, strings.Join(where, " AND "))

	default: // hosts
		if search != "" {
			where = append(where, "LOWER(h.host) LIKE ?")
			args = append(args, "%"+search+"%")
		}
		q = fmt.Sprintf(`
			SELECT
				h.host AS k,
				h.host AS name,
				MAX(n.node_name) AS sub,
				MIN(n.is_direct) AS is_dir,
				COALESCE(SUM(a.upload), 0), COALESCE(SUM(a.download), 0),
				COALESCE(SUM(a.upload + a.download), 0) AS total,
				COALESCE(SUM(a.conn_count), 0)
			FROM %s a
			%s
			WHERE %s
			GROUP BY a.host_id
			ORDER BY total DESC
			LIMIT ?`, r.Table, joinSQL, strings.Join(where, " AND "))
	}

	args = append(args, sqlLimit)
	var rows *sql.Rows
	rows, err := s.reader.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []RankingRow
	for rows.Next() {
		var row RankingRow
		var isDir int
		if err := rows.Scan(
			&row.Key, &row.Name, &row.SubLabel, &isDir,
			&row.UpBytes, &row.DownBytes, &row.Total, &row.Conns,
		); err != nil {
			return nil, err
		}
		row.IsDirect = isDir == 1
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if tab == "devices" {
		filtered := make([]RankingRow, 0, len(out))
		for _, row := range out {
			row.Name = s.resolveDeviceName(row.Key, row.Name)
			if search != "" {
				name := strings.ToLower(row.Name)
				key := strings.ToLower(row.Key)
				if !strings.Contains(name, search) && !strings.Contains(key, search) {
					continue
				}
			}
			filtered = append(filtered, row)
		}
		out = filtered
		if len(out) > limit {
			out = out[:limit]
		}
	}

	if tab == "hosts" && groupDomain && len(out) > 0 {
		merged := make(map[string]*RankingRow, len(out))
		for _, row := range out {
			mg := groupMainDomain(row.Key)
			cur := merged[mg]
			if cur == nil {
				cp := row
				cp.Key = mg
				cp.Name = mg
				merged[mg] = &cp
			} else {
				cur.UpBytes += row.UpBytes
				cur.DownBytes += row.DownBytes
				cur.Total += row.Total
				cur.Conns += row.Conns
				if !row.IsDirect {
					cur.IsDirect = false
				}
			}
		}
		out = make([]RankingRow, 0, len(merged))
		for _, v := range merged {
			out = append(out, *v)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Total > out[j].Total })
		if len(out) > limit {
			out = out[:limit]
		}
	}

	var maxTotal int64
	for _, row := range out {
		if row.Total > maxTotal {
			maxTotal = row.Total
		}
	}
	if maxTotal > 0 {
		for i := range out {
			out[i].Ratio = float64(out[i].Total) * 100 / float64(maxTotal)
		}
	}
	return out, nil
}

func (s *Store) QuerySessionsFiltered(deviceKey, hostKey, nodeKey, ruleKey string, startTS, endTS int64, hideDirect, groupDomain bool, limit int) ([]SessionView, error) {
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	where := []string{"1=1"}
	args := []any{}

	if startTS > 0 {
		where = append(where, "s.last_seen_ts >= ?")
		args = append(args, startTS)
	}
	if endTS > 0 {
		where = append(where, "s.last_seen_ts <= ?")
		args = append(args, endTS)
	}

	if hideDirect {
		where = append(where, "n.is_direct = 0")
	}
	if deviceKey != "" {
		where = append(where, "d.src_ip = ?")
		args = append(args, deviceKey)
	}
	if hostKey != "" {
		if groupDomain && net.ParseIP(hostKey) == nil {
			where = append(where, "(h.host = ? OR h.host LIKE ?)")
			args = append(args, hostKey, "%."+hostKey)
		} else {
			where = append(where, "h.host = ?")
			args = append(args, hostKey)
		}
	}
	if nodeKey != "" {
		where = append(where, "n.node_name = ?")
		args = append(args, nodeKey)
	}
	if ruleKey != "" {
		where = append(where, "(CASE WHEN r.rule_payload != '' THEN r.rule_type || ' · ' || r.rule_payload ELSE r.rule_type END) = ?")
		args = append(args, ruleKey)
	}
	args = append(args, limit)

	q := fmt.Sprintf(`
		SELECT
			s.conn_id, s.start_ts, s.last_seen_ts,
			d.src_ip, COALESCE(d.device_name, ''),
			h.host, n.node_name,
			CASE WHEN r.rule_payload != '' THEN r.rule_type || ' · ' || r.rule_payload ELSE r.rule_type END,
			s.proto_id, s.upload, s.download, s.is_closed
		FROM conn_sessions s
		JOIN dim_devices d ON d.id = s.device_id
		JOIN dim_hosts   h ON h.id = s.host_id
		JOIN dim_nodes   n ON n.id = s.node_id
		JOIN dim_rules   r ON r.id = s.rule_id
		WHERE %s
		ORDER BY s.last_seen_ts DESC
		LIMIT ?`, strings.Join(where, " AND "))

	rows, err := s.reader.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SessionView
	for rows.Next() {
		var v SessionView
		var pid uint8
		var closed int
		var srcIP, dbName string
		if err := rows.Scan(
			&v.ConnID, &v.StartTS, &v.LastSeenTS,
			&srcIP, &dbName, &v.Host, &v.Node, &v.Rule,
			&pid, &v.Upload, &v.Download, &closed,
		); err != nil {
			return nil, err
		}
		v.Device = s.resolveDeviceName(srcIP, dbName)
		v.Proto = classifier.ProtoLabel(pid)
		v.IsClosed = closed == 1
		out = append(out, v)
	}
	return out, rows.Err()
}
