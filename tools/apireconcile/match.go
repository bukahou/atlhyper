package main

import (
	"regexp"
	"strings"
)

// webWildcard 前端路径里解析不出的一段
const webWildcard = "{}"

// 每段对上的分数：形状完全一致的分高，好让 /incidents/{} 对上 /incidents/{id} 而不是 /incidents/stats
const (
	scoreExact     = 3 // 字面对字面且相同、{} 对路由参数
	scorePartial   = 1 // 字面（或部分字面）对路由参数、部分字面对字面
	scoreWildcards = 0 // {} 对路由的字面段：可能对上，但说不准
)

func routeKey(method, path string) string { return method + " " + path }

// isRouteParam 路由模式里的参数段，如 {id}
func isRouteParam(seg string) bool {
	return len(seg) > 2 && strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}")
}

// matchScore 前端路径能不能落到这个路由模式上，以及对得多准（段数必须相同；{} 只代表一段）
func matchScore(webPath, routePath string) (int, bool) {
	ws := strings.Split(webPath, "/")
	rs := strings.Split(routePath, "/")
	if len(ws) != len(rs) {
		return 0, false
	}
	score := 0
	for i := range ws {
		s, ok := segmentScore(ws[i], rs[i])
		if !ok {
			return 0, false
		}
		score += s
	}
	return score, true
}

func segmentScore(web, route string) (int, bool) {
	switch {
	case isRouteParam(route) && web == webWildcard:
		return scoreExact, true
	case isRouteParam(route):
		return scorePartial, web != ""
	case web == route:
		return scoreExact, true
	case web == webWildcard:
		return scoreWildcards, true
	case strings.Contains(web, webWildcard):
		return scorePartial, partialSegmentPattern(web).MatchString(route)
	default:
		return 0, false
	}
}

// partialSegmentPattern 部分字面的一段（如 v{}）转成只在这一段里匹配的正则
func partialSegmentPattern(web string) *regexp.Regexp {
	parts := strings.Split(web, webWildcard)
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile("^" + strings.Join(parts, "[^/]*") + "$")
}
