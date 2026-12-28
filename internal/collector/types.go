package collector

// ConnectionsSnapshot 对应 mihomo GET/WS /connections 响应结构。
type ConnectionsSnapshot struct {
	DownloadTotal int64        `json:"downloadTotal"`
	UploadTotal   int64        `json:"uploadTotal"`
	Connections   []MihomoConn `json:"connections"`
	Memory        int64        `json:"memory"`
}

type MihomoConn struct {
	ID          string         `json:"id"`
	Metadata    ConnMetadata   `json:"metadata"`
	Upload      int64          `json:"upload"`
	Download    int64          `json:"download"`
	Start       string         `json:"start"`
	Chains      []string       `json:"chains"`
	Rule        string         `json:"rule"`
	RulePayload string         `json:"rulePayload"`
}

type ConnMetadata struct {
	Network          string   `json:"network"`
	Type             string   `json:"type"`
	SourceIP         string   `json:"sourceIP"`
	DestinationIP    string   `json:"destinationIP"`
	DestinationGeoIP []string `json:"destinationGeoIP"`
	SourcePort       string   `json:"sourcePort"`
	DestinationPort  string   `json:"destinationPort"`
	Host             string   `json:"host"`
	Process          string   `json:"process"`
}

type VersionResp struct {
	Version string `json:"version"`
	Meta    bool   `json:"meta"`
}

type ConfigsResp struct {
	Mode string `json:"mode"`
	Tun  struct {
		Enable bool   `json:"enable"`
		Stack  string `json:"stack"`
	} `json:"tun"`
}

type MemoryResp struct {
	Inuse int64 `json:"inuse"`
}

type RulesResp struct {
	Rules []RuleItem `json:"rules"`
}

type RuleItem struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
	Proxy   string `json:"proxy"`
}

type ProxiesResp struct {
	Proxies map[string]ProxyItem `json:"proxies"`
}

type ProxyItem struct {
	Name    string        `json:"name"`
	Type    string        `json:"type"`
	Alive   bool          `json:"alive"`
	Now     string        `json:"now"`
	History []DelayRecord `json:"history"`
}

type DelayRecord struct {
	Time  string `json:"time"`
	Delay uint16 `json:"delay"`
}

// NodeLatency 用于仪表盘左侧「核心节点延迟」展示。
type NodeLatency struct {
	Name  string `json:"name"`
	Code  string `json:"code"`
	Delay uint16 `json:"delay"`
	Alive bool   `json:"alive"`
}

// CoreMeta 汇总代理核心只读状态信息。
type CoreMeta struct {
	Online      bool          `json:"online"`
	Version     string        `json:"version"`
	Mode        string        `json:"mode"`
	Stack       string        `json:"stack"`
	MemoryBytes int64         `json:"memory_bytes"`
	ActiveConns int           `json:"active_conns"`
	RuleGroups  int           `json:"rule_groups"`
	RuleCount   int           `json:"rule_count"`
	UpTotal     int64         `json:"up_total"`
	DownTotal   int64         `json:"down_total"`
	LastSyncTS  int64         `json:"last_sync_ts"`
	Nodes       []NodeLatency `json:"nodes"`
}
