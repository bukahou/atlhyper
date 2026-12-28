package gateway

import (
	"net/http"
	"strings"

	"AtlHyper/atlhyper_master_v2/telemetry"
	"AtlHyper/atlhyper_master_v2/webui"
	"AtlHyper/common/httpgzip"
)

// frontDoor 端口上的分工：/api/ 与 /health 归接口，外部程序的几处（见 program_door.go）归它们自己那一侧，其余归网页。
// 限流、鉴权、审计、请求日志、链路都只在接口那一侧，网页与静态文件不进去（不占接口的限流额度）；
// 固定的响应头与压缩三边一样
func frontDoor(api, programs, pages http.Handler) http.Handler {
	api = telemetry.HTTPServer(api, untracedPaths...)
	return webui.WithSecurityHeaders(httpgzip.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == healthPath:
			api.ServeHTTP(w, r)
		case isProgramPath(r.URL.Path):
			programs.ServeHTTP(w, r)
		default:
			pages.ServeHTTP(w, r)
		}
	})))
}
