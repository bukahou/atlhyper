package middleware

import (
	"net/http"
	"regexp"
	"strings"

	"AtlHyper/atlhyper_master/store/database"
)

// 路由模式里的路径参数（{name} 或 {name...}）
var patternWildcard = regexp.MustCompile(`\{([A-Za-z0-9_]+)(?:\.\.\.)?\}`)

// auditTarget 这次操作的对象：处理函数交过来的优先；否则取路由的路径参数（namespace / name 各归各位，
// 其余按出现顺序用 / 连起来作名字，如 owner/repo、traceId/spanId）；都没有时为 nil
func auditTarget(r *http.Request, kind string, note *auditTargetNote) *database.AuditTarget {
	if note != nil {
		return &database.AuditTarget{Kind: kind, Namespace: note.namespace, Name: note.name}
	}
	t := database.AuditTarget{Kind: kind}
	var rest []string
	for _, m := range patternWildcard.FindAllStringSubmatch(r.Pattern, -1) {
		v := r.PathValue(m[1])
		switch m[1] {
		case "namespace":
			t.Namespace = v
		case "name":
			t.Name = v
		default:
			if v != "" {
				rest = append(rest, v)
			}
		}
	}
	if t.Name == "" {
		t.Name = strings.Join(rest, "/")
	} else if len(rest) > 0 {
		// 例：{namespace}/{kind}/{name}：kind 不进名字
		t.Name = strings.Join(append(rest, t.Name), "/")
	}
	if t.Name == "" && t.Namespace == "" {
		return nil
	}
	return &t
}
