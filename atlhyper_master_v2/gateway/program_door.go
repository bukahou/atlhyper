package gateway

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/httprate"

	"AtlHyper/atlhyper_master_v2/auth/programaccess"
	"AtlHyper/atlhyper_master_v2/gateway/clientip"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// 外部程序（Claude 这类 MCP 客户端）直接来调的几处：MCP 入口、授权的三个端点、/.well-known/ 下的发现文件。
//
// 它们不靠 Cookie 认人，给网页与接口用的中间件一样都不经过，各自要的在这里配齐：
//
//	来源地址 → 按地址限次 → 请求体上限 → 请求日志（只记路径；MCP 入口不记，每次调用另有审计）→ 处理
//
// 写超时由 MCP 入口自己放宽（工具可能跑得比 60 秒久）；认证在各处理函数里，每个请求都有；固定的响应头与压缩整个端口一样

// 限次（每分钟），除 InTotal 之外都按来源算（IPv6 一段 /64 算一个）。授权端点是人的浏览器来的，不登录就能来，每次写一行库。
// 另外几处是程序来的：网页版 Claude 从它自己的服务器来，很多用户共用几个地址，⛔ 不能按一个人的量定；
// 认出是谁之后另按人限（MASTER_MCP_RATE_LIMIT_PER_MINUTE）
const (
	authorizePerMinute = 60
	// authorizePerMinuteInTotal 所有来源合计。接一个程序只来一两次，五个来源一起用满才碰得到；
	// 它乘以请求有效的 10 分钟，就是库里最多有几个在等人点允许（auth/programaccess 的 maxWaiting，改这里要一起看）
	authorizePerMinuteInTotal = 300
	tokenPerMinute            = 1200
	mcpPerMinute              = 6000
)

// maxAuthorizationBodyBytes 授权端点收表单，正常的只有几百字节
const maxAuthorizationBodyBytes = 64 << 10

// ProgramIssuer 授权的几个端点与发现文件（auth/programaccess.ProgramAccess 满足）
type ProgramIssuer interface {
	Register(mux *http.ServeMux)
}

// ProgramDoorConfig 外部程序那一侧要的；MCP 为 nil = 没有打开
type ProgramDoorConfig struct {
	MCP            http.Handler
	Issuer         ProgramIssuer
	ClientIPHeader string
}

// isProgramPath 归外部程序那一侧的地址。没打开时也归它：⛔ 不能让网页接走，程序会把一页 HTML 当成回答
func isProgramPath(path string) bool {
	for _, own := range []string{programaccess.EndpointPath, programaccess.IssuerPath, programaccess.WellKnownPath} {
		if path == own || strings.HasPrefix(path, own+"/") {
			return true
		}
	}
	return false
}

func newProgramDoor(cfg ProgramDoorConfig) http.Handler {
	if cfg.MCP == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "MCP is not enabled on this installation", http.StatusNotFound)
		})
	}
	issuing := http.NewServeMux()
	cfg.Issuer.Register(issuing)
	limit := func(perMinute int) func(http.Handler) http.Handler {
		return limitPrograms(perMinute, func(r *http.Request) string { return clientip.RateKey(r, cfg.ClientIPHeader) })
	}
	inTotal := limitPrograms(authorizePerMinuteInTotal, func(*http.Request) string { return "all" })
	small := middleware.LimitBody(maxAuthorizationBodyBytes)

	mux := http.NewServeMux()
	mux.Handle(programaccess.EndpointPath, limit(mcpPerMinute)(cfg.MCP))
	// 合计的那一道在里面：被按来源挡掉的不占合计的额度，一个来源用不完大家的
	mux.Handle(programaccess.AuthorizePath, limit(authorizePerMinute)(inTotal(small(middleware.Logging(issuing)))))
	machines := limit(tokenPerMinute)(small(middleware.Logging(issuing)))
	mux.Handle(programaccess.IssuerPath+"/", machines)
	mux.Handle(programaccess.WellKnownPath+"/", machines)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(programaccess.WithSource(r.Context(), clientip.FromRequest(r, cfg.ClientIPHeader))))
	})
}

// limitPrograms 每个键每分钟 perMinute 次；回答的样子照 OAuth 的错误（RFC 6749 §5.2），带 Retry-After
func limitPrograms(perMinute int, key func(*http.Request) string) func(http.Handler) http.Handler {
	return httprate.Limit(perMinute, time.Minute,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) { return key(r), nil }),
		httprate.WithLimitHandler(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"temporarily_unavailable","error_description":"too many requests; retry later"}`))
		}),
	)
}
