package classifier

import "strings"

// 协议枚举 ID（直接存 SQLite 整数列，无需单独字典表）。
const (
	ProtoOther uint8 = 0
	ProtoTLS   uint8 = 1 // HTTPS / TLS
	ProtoQUIC  uint8 = 2 // QUIC / UDP
	ProtoDNS   uint8 = 3 // DNS / DoH
)

// ClassifyProto 基于传输层协议与目标端口进行启发式识别。
// mihomo API 不提供 DPI，因此这里采用工业界常见的轻量估算方式。
func ClassifyProto(network, dstPort, host string) uint8 {
	net := strings.ToLower(strings.TrimSpace(network))
	port := strings.TrimSpace(dstPort)
	h := strings.ToLower(host)

	// DNS / DoH / DoT
	if port == "53" || port == "853" || port == "5353" ||
		strings.Contains(h, "dns.google") ||
		strings.Contains(h, "cloudflare-dns.com") ||
		strings.Contains(h, "dns.alidns.com") ||
		strings.Contains(h, "doh.") {
		return ProtoDNS
	}

	// QUIC / UDP
	if net == "udp" {
		if port == "443" || port == "8443" {
			return ProtoQUIC
		}
		return ProtoQUIC
	}

	// HTTPS / TLS
	if net == "tcp" {
		if port == "443" || port == "8443" || port == "465" || port == "993" {
			return ProtoTLS
		}
	}

	return ProtoOther
}

// ProtoLabel 返回协议展示名称。
func ProtoLabel(id uint8) string {
	switch id {
	case ProtoTLS:
		return "HTTPS / TLS"
	case ProtoQUIC:
		return "QUIC / UDP"
	case ProtoDNS:
		return "DNS / DoH"
	default:
		return "其他协议"
	}
}
