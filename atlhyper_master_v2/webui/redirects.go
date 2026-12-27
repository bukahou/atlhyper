package webui

import (
	"net/url"
	"strings"
)

// movedPages 旧界面的地址 → 新界面的对应页（书签与已经发出去的通知里还有这些地址），不分大小写。
// 事件另有带编号的写法，见 redirectTarget
var movedPages = map[string]string{
	"/aiops/incidents": "/incidents",
	"/overview":        "/",
	"/aiops/chat":      "/ask",
	"/aiops/topology":  "/services/map",
	"/aiops/risk":      "/services",
	"/observe/apm":     "/services",
	"/observe/logs":    "/logs",
	"/observe/metrics": "/infra",
	"/observe/slo":     "/slo",

	"/cluster/node":        "/infra",
	"/cluster/pod":         "/infra/resources/pod",
	"/cluster/deployment":  "/infra/resources/deployment",
	"/cluster/statefulset": "/infra/resources/statefulset",
	"/cluster/daemonset":   "/infra/resources/daemonset",
	"/cluster/job":         "/infra/resources/job",
	"/cluster/cronjob":     "/infra/resources/cronjob",
	"/cluster/service":     "/infra/resources/service",
	"/cluster/ingress":     "/infra/resources/ingress",
	"/cluster/netpol":      "/infra/resources/networkpolicy",
	"/cluster/pv":          "/infra/resources/persistentvolume",
	"/cluster/pvc":         "/infra/resources/persistentvolumeclaim",
	"/cluster/sa":          "/infra/resources/serviceaccount",
	"/cluster/namespace":   "/infra/resources/namespace",
	"/cluster/quota":       "/infra/resources/resourcequota",
	"/cluster/limit":       "/infra/resources/limitrange",
	"/cluster/event":       "/infra/resources/event",

	"/admin/audit":            "/settings/audit",
	"/admin/commands":         "/settings/audit",
	"/admin/clusters":         "/settings/clusters",
	"/admin/users":            "/settings/members",
	"/admin/roles":            "/settings/members",
	"/admin/service-accounts": "/settings/members",

	"/settings/notif": "/settings/notify",
	"/about":          "/settings/about",
	// 设置 · GitHub 改名为设置 · 代码来源，GitHub 连接与仓库在它的「GitHub」页签
	"/settings/github": "/settings/code?tab=github",
}

// oldPrefix 新界面曾经在这个前缀下
const oldPrefix = "next"

// redirectTarget 这个地址该跳到哪（查询串照带）；不用跳时为空
func redirectTarget(path pagePath, rawQuery string) string {
	if !path.tidy {
		return withQuery(path.String(), rawQuery)
	}
	if len(path.segments) == 0 {
		return ""
	}
	if path.segments[0] == oldPrefix {
		return withQuery(joinPath(path.segments[1:]), rawQuery)
	}
	from := strings.ToLower(path.String())
	to, moved := movedPages[from]
	if !moved {
		return ""
	}
	// 旧通知里的事件链接：/aiops/incidents?incident=<编号>
	if from == "/aiops/incidents" {
		if q, err := url.ParseQuery(rawQuery); err == nil && isName(q.Get("incident")) && q.Get("incident") != "" {
			to = joinPath([]string{"incidents", q.Get("incident")})
		}
	}
	return withQuery(to, rawQuery)
}

// withQuery 把原来的查询串带到新地址上；新地址自己写明了的参数以它为准
func withQuery(to, rawQuery string) string {
	path, own, hasOwn := strings.Cut(to, "?")
	if hasOwn {
		name, _, _ := strings.Cut(own, "=")
		kept := []string{}
		for _, pair := range strings.Split(rawQuery, "&") {
			if key, _, _ := strings.Cut(pair, "="); pair != "" && key != name {
				kept = append(kept, pair)
			}
		}
		rawQuery = strings.Join(append(kept, own), "&")
	}
	if rawQuery == "" {
		return path
	}
	return path + "?" + rawQuery
}
