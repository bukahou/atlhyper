package gateway

import (
	"net/http"
	"strings"

	"AtlHyper/atlhyper_master/api/webui"
	"AtlHyper/atlhyper_master/self/telemetry"
	"AtlHyper/common/httpgzip"
)

// frontDoor 端口上的分工：/api/ 与 /health 归接口，外部程序的几处（见 program_door.go）、不在 K8s 里的机器来的几处
// （见 machine_door.go）各归自己那一侧，其余归网页。
// 限流、鉴权、审计、请求日志、链路都只在接口那一侧，网页与静态文件不进去（不占接口的限流额度）；
// 固定的响应头与压缩都一样
func frontDoor(api, programs, machines, pages http.Handler) http.Handler {
	api = telemetry.HTTPServer(api, untracedPaths...)
	return webui.WithSecurityHeaders(httpgzip.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == healthPath:
			api.ServeHTTP(w, r)
		case isProgramPath(r.URL.Path):
			programs.ServeHTTP(w, r)
		case isMachinePath(r.URL.Path):
			machines.ServeHTTP(w, r)
		default:
			pages.ServeHTTP(w, r)
		}
	})))
}
