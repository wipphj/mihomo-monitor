package classifier

import "strings"

// GeoInfo 保存轻量地区标识（无外部 MMDB 依赖）。
type GeoInfo struct {
	Code string
	Name string
	Lat  float64
	Lon  float64
}

var geoTable = map[string]GeoInfo{
	"CN": {Code: "CN", Name: "中国"},
	"HK": {Code: "HK", Name: "香港"},
	"TW": {Code: "TW", Name: "台湾"},
	"MO": {Code: "MO", Name: "澳门"},
	"SG": {Code: "SG", Name: "新加坡"},
	"JP": {Code: "JP", Name: "日本"},
	"KR": {Code: "KR", Name: "韩国"},
	"US": {Code: "US", Name: "美国"},
	"CA": {Code: "CA", Name: "加拿大"},
	"GB": {Code: "GB", Name: "英国"},
	"DE": {Code: "DE", Name: "德国"},
	"NL": {Code: "NL", Name: "荷兰"},
	"FR": {Code: "FR", Name: "法国"},
	"AU": {Code: "AU", Name: "澳大利亚"},
	"RU": {Code: "RU", Name: "俄罗斯"},
	"XX": {Code: "XX", Name: "未知"},
}

var nodeGeoKeywords = []struct {
	keyword string
	code    string
}{
	{"香港", "HK"}, {"hk", "HK"},
	{"新加坡", "SG"}, {"sg", "SG"},
	{"日本", "JP"}, {"东京", "JP"}, {"jp", "JP"},
	{"台湾", "TW"}, {"tw", "TW"},
	{"韩国", "KR"}, {"kr", "KR"},
	{"美国", "US"}, {"圣何塞", "US"}, {"洛杉矶", "US"}, {"us", "US"},
	{"德国", "DE"}, {"de", "DE"},
	{"英国", "GB"}, {"gb", "GB"}, {"uk", "GB"},
	{"荷兰", "NL"}, {"nl", "NL"},
	{"法国", "FR"}, {"fr", "FR"},
	{"direct", "CN"}, {"直连", "CN"}, {"中国", "CN"},
}

// ResolveGeo 仅依赖 mihomo 原生字段与节点名关键词做轻量标识（零外部依赖）。
func ResolveGeo(geoList []string, nodeName string, isDirect bool) GeoInfo {
	for _, raw := range geoList {
		code := strings.ToUpper(strings.TrimSpace(raw))
		if code == "" || code == "PRIVATE" || code == "LAN" {
			continue
		}
		if info, ok := geoTable[code]; ok {
			return info
		}
		return GeoInfo{Code: code, Name: code}
	}
	if isDirect {
		return geoTable["CN"]
	}
	lower := strings.ToLower(nodeName)
	for _, kw := range nodeGeoKeywords {
		if strings.Contains(lower, kw.keyword) {
			if info, ok := geoTable[kw.code]; ok {
				return info
			}
		}
	}
	return geoTable["XX"]
}
