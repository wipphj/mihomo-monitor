package classifier

import "strings"

// CategoryInfo 描述应用分类的机器键与展示名。
type CategoryInfo struct {
	Key   string
	Label string
}

var appLabels = map[string]string{
	"video":  "视频与流媒体",
	"dev":    "开发与代码",
	"ai":     "AI / LLM",
	"cloud":  "云服务与办公",
	"social": "社交与通讯",
	"game":   "游戏与下载",
	"other":  "其他应用",
}

// 按优先级匹配的域名后缀表，可按需扩充。
var domainRules = []struct {
	suffix   string
	category string
}{
	// AI / LLM
	{"openai.com", "ai"},
	{"chatgpt.com", "ai"},
	{"oaistatic.com", "ai"},
	{"anthropic.com", "ai"},
	{"claude.ai", "ai"},
	{"gemini.google.com", "ai"},
	{"googleapis.com", "ai"},
	{"perplexity.ai", "ai"},
	{"huggingface.co", "ai"},
	{"deepseek.com", "ai"},
	{"cursor.sh", "ai"},

	// 视频与流媒体
	{"googlevideo.com", "video"},
	{"youtube.com", "video"},
	{"ytimg.com", "video"},
	{"netflix.com", "video"},
	{"nflxvideo.net", "video"},
	{"bilibili.com", "video"},
	{"bilivideo.com", "video"},
	{"hdslb.com", "video"},
	{"twitch.tv", "video"},
	{"disneyplus.com", "video"},
	{"spotify.com", "video"},
	{"tiktok.com", "video"},
	{"douyin.com", "video"},
	{"iqiyi.com", "video"},
	{"v.qq.com", "video"},

	// 开发与代码
	{"github.com", "dev"},
	{"githubusercontent.com", "dev"},
	{"githubassets.com", "dev"},
	{"npmjs.org", "dev"},
	{"npmjs.com", "dev"},
	{"pypi.org", "dev"},
	{"golang.org", "dev"},
	{"go.dev", "dev"},
	{"docker.io", "dev"},
	{"docker.com", "dev"},
	{"ghcr.io", "dev"},
	{"gitlab.com", "dev"},
	{"stackoverflow.com", "dev"},
	{"vercel.com", "dev"},
	{"cloudflare.com", "dev"},
	{"crates.io", "dev"},

	// 云服务与办公
	{"icloud.com", "cloud"},
	{"apple.com", "cloud"},
	{"mzstatic.com", "cloud"},
	{"microsoft.com", "cloud"},
	{"office.com", "cloud"},
	{"live.com", "cloud"},
	{"onedrive.com", "cloud"},
	{"google.com", "cloud"},
	{"gstatic.com", "cloud"},
	{"amazonaws.com", "cloud"},
	{"azure.com", "cloud"},
	{"notion.so", "cloud"},
	{"slack.com", "cloud"},
	{"dropbox.com", "cloud"},
	{"feishu.cn", "cloud"},
	{"dingtalk.com", "cloud"},

	// 社交与通讯
	{"telegram.org", "social"},
	{"t.me", "social"},
	{"x.com", "social"},
	{"twitter.com", "social"},
	{"twimg.com", "social"},
	{"discord.com", "social"},
	{"discordapp.net", "social"},
	{"reddit.com", "social"},
	{"instagram.com", "social"},
	{"facebook.com", "social"},
	{"whatsapp.com", "social"},
	{"weixin.qq.com", "social"},

	// 游戏与下载
	{"steampowered.com", "game"},
	{"steamcontent.com", "game"},
	{"steamcommunity.com", "game"},
	{"epicgames.com", "game"},
	{"playstation.net", "game"},
	{"nintendo.net", "game"},
}

// NormalizeHost 统一清洗域名（小写、去首尾空白与末尾点号）。
func NormalizeHost(host, dstIP string) string {
	h := strings.TrimSpace(strings.ToLower(host))
	h = strings.TrimSuffix(h, ".")
	if h == "" {
		h = strings.TrimSpace(dstIP)
	}
	if h == "" {
		return "unknown"
	}
	return h
}

// ClassifyApp 根据域名后缀返回应用分类键。
func ClassifyApp(host string) string {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return "other"
	}
	for _, r := range domainRules {
		if h == r.suffix || strings.HasSuffix(h, "."+r.suffix) {
			return r.category
		}
	}
	return "other"
}

// AppLabel 返回应用分类的中文显示名。
func AppLabel(category string) string {
	if label, ok := appLabels[category]; ok {
		return label
	}
	return "其他应用"
}
