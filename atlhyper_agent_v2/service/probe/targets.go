package probe

import (
	"sort"
	"strings"

	"AtlHyper/model_v3/probe"
)

// maxHostLength DNS 名字的上限
const maxHostLength = 253

// target 一个探测目标；NoTLS 是路由资源里看不到 TLS（见 opening.go）
type target struct {
	probe.Target
	NoTLS bool
}

// composeTargets 探测目标 = 路由资源里的域名（去掉通配与不合格的名字），配置取 Master 上的（没配的用默认值）。
// 配置里有、路由里没有的域名一律不打：Master 的配置不能让 Agent 去连路由之外的地址（G9）
func composeTargets(hosts map[string]bool, configured []probe.Target) []target {
	byHost := make(map[string]probe.Target, len(configured))
	for _, t := range configured {
		if t.Validate() == nil {
			byHost[strings.ToLower(t.Host)] = t
		}
	}
	out := make([]target, 0, len(hosts))
	for host, noTLS := range hosts {
		h := strings.ToLower(host)
		if !validHost(h) {
			continue
		}
		t, ok := byHost[h]
		if !ok {
			t = probe.DefaultTarget(h)
		}
		t.Host = h
		out = append(out, target{Target: t, NoTLS: noTLS})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out
}

// validHost 只认普通域名：字母、数字、连字符组成的标签，用点连接；通配（*.example.com）、IP、带端口或路径的都不认
func validHost(h string) bool {
	if h == "" || len(h) > maxHostLength || !strings.Contains(h, ".") {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	// 最后一段全是数字的是 IP 地址
	last := h[strings.LastIndexByte(h, '.')+1:]
	return strings.IndexFunc(last, func(r rune) bool { return r < '0' || r > '9' }) >= 0
}
