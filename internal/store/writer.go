package store

import (
	"fmt"
	"time"
)

// AggKey 表示一个分钟级多维聚合桶的联合主键。
type AggKey struct {
	BucketMin int64
	DeviceID  int64
	HostID    int64
	NodeID    int64
	RuleID    int64
	GeoID     int64
	ProtoID   uint8
}

// AggDelta 记录一个时间桶内累计的增量字节与新建连接数。
type AggDelta struct {
	Up    int64
	Down  int64
	Conns int64
}

// SessionRecord 表示一条需要同步到 conn_sessions 的连接会话变更。
type SessionRecord struct {
	ConnID     string
	StartTS    int64
	LastSeenTS int64
	DeviceID   int64
	HostID     int64
	NodeID     int64
	RuleID     int64
	GeoID      int64
	ProtoID    uint8
	Upload     int64
	Download   int64
	IsClosed   int
}

// Flush 在单个 SQLite 事务中同时 UPSERT 三层聚合表与会话明细表。
func (s *Store) Flush(deltas map[AggKey]AggDelta, sessions []SessionRecord) error {
	if len(deltas) == 0 && len(sessions) == 0 {
		return nil
	}

	tx, err := s.writer.Begin()
	if err != nil {
		return fmt.Errorf("开启 flush 事务失败: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	if len(deltas) > 0 {
		stmtMin, e := tx.Prepare(`
			INSERT INTO agg_minute (
				bucket_min, device_id, host_id, node_id, rule_id, geo_id, proto_id,
				upload, download, conn_count
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (bucket_min, device_id, host_id, node_id, rule_id, geo_id, proto_id)
			DO UPDATE SET
				upload     = upload     + excluded.upload,
				download   = download   + excluded.download,
				conn_count = conn_count + excluded.conn_count
		`)
		if e != nil {
			err = e
			return err
		}
		defer stmtMin.Close()

		stmtHour, e := tx.Prepare(`
			INSERT INTO agg_hour (
				bucket_hour, device_id, host_id, node_id, rule_id, geo_id, proto_id,
				upload, download, conn_count
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (bucket_hour, device_id, host_id, node_id, rule_id, geo_id, proto_id)
			DO UPDATE SET
				upload     = upload     + excluded.upload,
				download   = download   + excluded.download,
				conn_count = conn_count + excluded.conn_count
		`)
		if e != nil {
			err = e
			return err
		}
		defer stmtHour.Close()

		stmtDay, e := tx.Prepare(`
			INSERT INTO agg_day (
				bucket_day, device_id, host_id, node_id, rule_id, geo_id, proto_id,
				upload, download, conn_count
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (bucket_day, device_id, host_id, node_id, rule_id, geo_id, proto_id)
			DO UPDATE SET
				upload     = upload     + excluded.upload,
				download   = download   + excluded.download,
				conn_count = conn_count + excluded.conn_count
		`)
		if e != nil {
			err = e
			return err
		}
		defer stmtDay.Close()

		for k, v := range deltas {
			if v.Up == 0 && v.Down == 0 && v.Conns == 0 {
				continue
			}
			t := time.Unix(k.BucketMin, 0).In(time.Local)
			bucketHour := (k.BucketMin / 3600) * 3600
			bucketDay := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local).Unix()

			if _, err = stmtMin.Exec(k.BucketMin, k.DeviceID, k.HostID, k.NodeID, k.RuleID, k.GeoID, k.ProtoID, v.Up, v.Down, v.Conns); err != nil {
				return err
			}
			if _, err = stmtHour.Exec(bucketHour, k.DeviceID, k.HostID, k.NodeID, k.RuleID, k.GeoID, k.ProtoID, v.Up, v.Down, v.Conns); err != nil {
				return err
			}
			if _, err = stmtDay.Exec(bucketDay, k.DeviceID, k.HostID, k.NodeID, k.RuleID, k.GeoID, k.ProtoID, v.Up, v.Down, v.Conns); err != nil {
				return err
			}
		}
	}

	if len(sessions) > 0 {
		stmtSess, e := tx.Prepare(`
			INSERT INTO conn_sessions (
				conn_id, start_ts, last_seen_ts, device_id, host_id, node_id, rule_id, geo_id, proto_id,
				upload, download, is_closed
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (conn_id) DO UPDATE SET
				last_seen_ts = excluded.last_seen_ts,
				upload       = excluded.upload,
				download     = excluded.download,
				is_closed    = excluded.is_closed
		`)
		if e != nil {
			err = e
			return err
		}
		defer stmtSess.Close()

		for _, r := range sessions {
			if _, err = stmtSess.Exec(
				r.ConnID, r.StartTS, r.LastSeenTS,
				r.DeviceID, r.HostID, r.NodeID, r.RuleID, r.GeoID, r.ProtoID,
				r.Upload, r.Download, r.IsClosed,
			); err != nil {
				return err
			}
		}
	}

	err = tx.Commit()
	return err
}

// WALCheckpoint 执行轻量 PASSIVE checkpoint，控制高流量下 WAL 文件峰值。
func (s *Store) WALCheckpoint() error {
	_, err := s.writer.Exec("PRAGMA wal_checkpoint(PASSIVE);")
	return err
}

// CleanupTTL 按保留天数清理各层过期数据（建议每小时调用一次）。
func (s *Store) CleanupTTL(sessionsDays, minuteDays, hourDays, dayDays int) error {
	now := time.Now().Unix()
	jobs := []struct {
		name string
		sql  string
		cut  int64
	}{
		{"conn_sessions", "DELETE FROM conn_sessions WHERE last_seen_ts < ?", now - int64(sessionsDays)*86400},
		{"agg_minute", "DELETE FROM agg_minute WHERE bucket_min < ?", now - int64(minuteDays)*86400},
		{"agg_hour", "DELETE FROM agg_hour WHERE bucket_hour < ?", now - int64(hourDays)*86400},
		{"agg_day", "DELETE FROM agg_day WHERE bucket_day < ?", now - int64(dayDays)*86400},
	}

	for _, j := range jobs {
		if _, err := s.writer.Exec(j.sql, j.cut); err != nil {
			return fmt.Errorf("清理 %s 失败: %w", j.name, err)
		}
	}
	_, _ = s.writer.Exec("PRAGMA wal_checkpoint(TRUNCATE);")
	_, _ = s.writer.Exec("PRAGMA optimize;")
	return nil
}
