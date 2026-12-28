package collector

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"sync"
	"time"

	"mihomo-monitor/internal/classifier"
	"mihomo-monitor/internal/store"
)

type seenConn struct {
	startTS  int64
	lastSeen int64
	lastUp   int64
	lastDown int64
	deviceID int64
	hostID   int64
	nodeID   int64
	ruleID   int64
	geoID    int64
	protoID  uint8
	dirty    bool
}

// Collector 通过 WebSocket 每秒采集连接增量并在内存中预聚合，交由定时 Flush 批量落盘。
type Collector struct {
	client        *Client
	store         *store.Store
	pollMs        int
	metaInterval  time.Duration
	deviceAliases map[string]string

	mu           sync.Mutex
	baselineDone bool
	seen         map[string]*seenConn
	aggBuf       map[store.AggKey]store.AggDelta
	sessBuf      map[string]store.SessionRecord

	metaMu         sync.RWMutex
	meta           CoreMeta
	lastSlowMetaTS int64
}

func NewCollector(client *Client, st *store.Store, pollMs int, metaInterval time.Duration, aliases map[string]string) *Collector {
	return &Collector{
		client:        client,
		store:         st,
		pollMs:        pollMs,
		metaInterval:  metaInterval,
		deviceAliases: aliases,
		seen:          make(map[string]*seenConn, 512),
		aggBuf:        make(map[store.AggKey]store.AggDelta, 512),
		sessBuf:       make(map[string]store.SessionRecord, 256),
		meta: CoreMeta{
			Mode: "rule",
		},
	}
}

func (c *Collector) Meta() CoreMeta {
	c.metaMu.RLock()
	defer c.metaMu.RUnlock()
	cp := c.meta
	if len(c.meta.Nodes) > 0 {
		cp.Nodes = make([]NodeLatency, len(c.meta.Nodes))
		copy(cp.Nodes, c.meta.Nodes)
	}
	return cp
}

func (c *Collector) RunConnections(ctx context.Context) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := c.streamOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		c.setOnline(false)
		log.Printf("[collector] /connections WebSocket 断开: %v，%s 后重连", err, backoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return
		}
		if backoff < 15*time.Second {
			backoff *= 2
		}
	}
}

func (c *Collector) streamOnce(ctx context.Context) error {
	conn, err := c.client.DialConnectionsWS(ctx, c.pollMs)
	if err != nil {
		return err
	}
	defer conn.Close()

	c.mu.Lock()
	c.baselineDone = false
	c.seen = make(map[string]*seenConn, 512)
	c.mu.Unlock()

	c.setOnline(true)
	log.Printf("[collector] 已连接 mihomo /connections WebSocket (interval=%dms)", c.pollMs)

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	for {
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		var snap ConnectionsSnapshot
		if err := json.Unmarshal(payload, &snap); err != nil {
			log.Printf("[collector] 解析快照失败: %v", err)
			continue
		}
		c.onSnapshot(time.Now().Unix(), snap)
	}
}

func (c *Collector) onSnapshot(now int64, snap ConnectionsSnapshot) {
	c.metaMu.Lock()
	c.meta.Online = true
	c.meta.ActiveConns = len(snap.Connections)
	c.meta.UpTotal = snap.UploadTotal
	c.meta.DownTotal = snap.DownloadTotal
	if snap.Memory > 0 {
		c.meta.MemoryBytes = snap.Memory
	}
	c.meta.LastSyncTS = now
	c.metaMu.Unlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	active := make(map[string]struct{}, len(snap.Connections))
	bucketMin := (now / 60) * 60

	if !c.baselineDone {
		for _, cn := range snap.Connections {
			s := c.buildSeen(now, cn)
			if s == nil {
				continue
			}
			s.dirty = false
			c.seen[cn.ID] = s
			active[cn.ID] = struct{}{}
		}
		c.baselineDone = true
		return
	}

	for _, cn := range snap.Connections {
		if cn.ID == "" {
			continue
		}
		active[cn.ID] = struct{}{}

		prev, exists := c.seen[cn.ID]
		if !exists {
			s := c.buildSeen(now, cn)
			if s == nil {
				continue
			}
			s.dirty = true
			c.seen[cn.ID] = s
			c.addAgg(bucketMin, s, cn.Upload, cn.Download, 1)
			c.sessBuf[cn.ID] = store.SessionRecord{
				ConnID:     cn.ID,
				StartTS:    s.startTS,
				LastSeenTS: now,
				DeviceID:   s.deviceID,
				HostID:     s.hostID,
				NodeID:     s.nodeID,
				RuleID:     s.ruleID,
				GeoID:      s.geoID,
				ProtoID:    s.protoID,
				Upload:     cn.Upload,
				Download:   cn.Download,
				IsClosed:   0,
			}
			continue
		}

		dUp := cn.Upload - prev.lastUp
		dDown := cn.Download - prev.lastDown
		if dUp < 0 || dDown < 0 {
			dUp, dDown = 0, 0
		}
		prev.lastUp = cn.Upload
		prev.lastDown = cn.Download
		prev.lastSeen = now

		if dUp == 0 && dDown == 0 {
			continue
		}
		c.addAgg(bucketMin, prev, dUp, dDown, 0)
		if dUp+dDown >= 64*1024 || !prev.dirty {
			prev.dirty = true
			c.sessBuf[cn.ID] = store.SessionRecord{
				ConnID:     cn.ID,
				StartTS:    prev.startTS,
				LastSeenTS: now,
				DeviceID:   prev.deviceID,
				HostID:     prev.hostID,
				NodeID:     prev.nodeID,
				RuleID:     prev.ruleID,
				GeoID:      prev.geoID,
				ProtoID:    prev.protoID,
				Upload:     cn.Upload,
				Download:   cn.Download,
				IsClosed:   0,
			}
		}
	}

	for id, prev := range c.seen {
		if _, ok := active[id]; !ok {
			if prev.dirty {
				c.sessBuf[id] = store.SessionRecord{
					ConnID:     id,
					StartTS:    prev.startTS,
					LastSeenTS: now,
					DeviceID:   prev.deviceID,
					HostID:     prev.hostID,
					NodeID:     prev.nodeID,
					RuleID:     prev.ruleID,
					GeoID:      prev.geoID,
					ProtoID:    prev.protoID,
					Upload:     prev.lastUp,
					Download:   prev.lastDown,
					IsClosed:   1,
				}
			}
			delete(c.seen, id)
		}
	}
}

func (c *Collector) buildSeen(now int64, cn MihomoConn) *seenConn {
	dict := c.store.Dict()

	nodeName := "UNKNOWN"
	isDirect := false
	if len(cn.Chains) > 0 {
		nodeName = cn.Chains[0]
		for _, ch := range cn.Chains {
			if strings.EqualFold(ch, "DIRECT") {
				isDirect = true
				nodeName = "DIRECT"
				break
			}
		}
	}

	srcIP := strings.TrimSpace(cn.Metadata.SourceIP)
	if srcIP == "" {
		srcIP = "127.0.0.1"
	}
	alias := c.deviceAliases[srcIP]

	host := classifier.NormalizeHost(cn.Metadata.Host, cn.Metadata.DestinationIP)
	appCat := classifier.ClassifyApp(host)
	protoID := classifier.ClassifyProto(cn.Metadata.Network, cn.Metadata.DestinationPort, host)
	geo := classifier.ResolveGeo(cn.Metadata.DestinationGeoIP, nodeName, isDirect)

	devID, err := dict.DeviceID(srcIP, alias)
	if err != nil {
		return nil
	}
	hostID, err := dict.HostID(host, appCat)
	if err != nil {
		return nil
	}
	nodeID, err := dict.NodeID(nodeName, isDirect)
	if err != nil {
		return nil
	}
	ruleID, err := dict.RuleID(cn.Rule, cn.RulePayload)
	if err != nil {
		return nil
	}
	geoID, err := dict.GeoID(geo)
	if err != nil {
		return nil
	}

	startTS := now
	if cn.Start != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, cn.Start); err == nil {
			startTS = parsed.Unix()
		}
	}

	return &seenConn{
		startTS:  startTS,
		lastSeen: now,
		lastUp:   cn.Upload,
		lastDown: cn.Download,
		deviceID: devID,
		hostID:   hostID,
		nodeID:   nodeID,
		ruleID:   ruleID,
		geoID:    geoID,
		protoID:  protoID,
	}
}

func (c *Collector) addAgg(bucketMin int64, s *seenConn, dUp, dDown, dConns int64) {
	k := store.AggKey{
		BucketMin: bucketMin,
		DeviceID:  s.deviceID,
		HostID:    s.hostID,
		NodeID:    s.nodeID,
		RuleID:    s.ruleID,
		GeoID:     s.geoID,
		ProtoID:   s.protoID,
	}
	cur := c.aggBuf[k]
	cur.Up += dUp
	cur.Down += dDown
	cur.Conns += dConns
	c.aggBuf[k] = cur
}

func (c *Collector) Flush() error {
	c.mu.Lock()
	if len(c.aggBuf) == 0 && len(c.sessBuf) == 0 {
		c.mu.Unlock()
		return nil
	}
	deltas := c.aggBuf
	c.aggBuf = make(map[store.AggKey]store.AggDelta, len(deltas))

	sessions := make([]store.SessionRecord, 0, len(c.sessBuf))
	for _, r := range c.sessBuf {
		sessions = append(sessions, r)
	}
	c.sessBuf = make(map[string]store.SessionRecord, len(c.sessBuf))
	c.mu.Unlock()

	if err := c.store.Flush(deltas, sessions); err != nil {
		c.mu.Lock()
		for k, v := range deltas {
			cur := c.aggBuf[k]
			cur.Up += v.Up
			cur.Down += v.Down
			cur.Conns += v.Conns
			c.aggBuf[k] = cur
		}
		for _, r := range sessions {
			if _, exists := c.sessBuf[r.ConnID]; !exists {
				c.sessBuf[r.ConnID] = r
			}
		}
		c.mu.Unlock()
		return err
	}
	return nil
}

func (c *Collector) RunMetaPoller(ctx context.Context) {
	c.refreshMeta(ctx)
	ticker := time.NewTicker(c.metaInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			c.refreshMeta(ctx)
		case <-ctx.Done():
			return
		}
	}
}

func (c *Collector) refreshMeta(ctx context.Context) {
	now := time.Now().Unix()

	// 仅在 WS 快照尚未带回内存数值时兜底请求 /memory
	c.metaMu.RLock()
	needMem := c.meta.MemoryBytes == 0
	needSlow := c.lastSlowMetaTS == 0 || now-c.lastSlowMetaTS >= 300
	c.metaMu.RUnlock()

	var mem MemoryResp
	if needMem {
		_ = c.client.getJSON(ctx, "/memory", &mem)
	}

	var ver VersionResp
	var rules RulesResp
	ruleGroups := map[string]struct{}{}
	if needSlow {
		_ = c.client.getJSON(ctx, "/version", &ver)
		_ = c.client.getJSON(ctx, "/rules", &rules)
		for _, r := range rules.Rules {
			if r.Proxy != "" {
				ruleGroups[r.Proxy] = struct{}{}
			}
		}
	}

	c.metaMu.Lock()
	if mem.Inuse > 0 {
		c.meta.MemoryBytes = mem.Inuse
	}
	if needSlow {
		if ver.Version != "" {
			c.meta.Version = ver.Version
		}
		if len(rules.Rules) > 0 {
			c.meta.RuleCount = len(rules.Rules)
			c.meta.RuleGroups = len(ruleGroups)
		}
		c.lastSlowMetaTS = now
	}
	c.metaMu.Unlock()
}

func (c *Collector) setOnline(online bool) {
	c.metaMu.Lock()
	c.meta.Online = online
	c.metaMu.Unlock()
}
