package mcpserver

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/httprate"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/auth/apitoken"
	"AtlHyper/atlhyper_master_v2/auth/programaccess"
	"AtlHyper/atlhyper_master_v2/gateway/clientip"
)

// caller 入口认出的调用者：服务账号（凭它的访问令牌）或成员（经他允许过的程序）
type caller struct {
	actor   toolbase.Actor
	via     string // 审计与下发者里的「经由」
	rateKey string // 按调用者限流的键
	address string // 从哪个地址来
	member  bool
}

type callerKey struct{}

var errNoCaller = errors.New("请求没有带着调用者")

// Handler 入口的 HTTP 处理器，挂在 MCP 的路径上。
//
//	服务账号的令牌（固定开头）→ 拒绝浏览器跨站请求 → 核对令牌 ┐
//	其余（含没带令牌的）→ 成员的外部程序那一侧核对 ───────────┴→ 按调用者限流 → MCP 协议处理（无状态，JSON 响应，请求体有上限）
//
// 没过的都由后一侧回答：401 里带着去哪里授权
func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) buildHandler() http.Handler {
	protocol := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		c, ok := r.Context().Value(callerKey{}).(caller)
		if !ok {
			return s.noTools
		}
		if server, known := s.byLevel[c.actor.Level]; known {
			return server
		}
		return s.noTools
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: s.cfg.MaxBodyBytes})

	perCaller := httprate.Limit(s.cfg.RateLimitPerMinute, time.Minute,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			c, _ := r.Context().Value(callerKey{}).(caller)
			return c.rateKey, nil
		}),
		httprate.WithLimitHandler(tooManyRequests),
	)
	serve := perCaller(s.waitForTools(protocol))
	members := s.cfg.Programs.Protect(s.asMember(serve), s.cfg.MaxBodyBytes)
	// 带着别处 Origin 的请求（浏览器里的跨站脚本、DNS 重绑定）一律拒绝；成员那一侧自己核对来源
	serviceAccounts := http.NewCrossOriginProtection().Handler(s.asServiceAccount(serve, members))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token, given := bearerToken(r); given && apitoken.HasPlaintextFormat(token) {
			serviceAccounts.ServeHTTP(w, r)
			return
		}
		members.ServeHTTP(w, r)
	})
}

// waitForTools 工具一次可能跑得比这个端口平时的写超时久：响应是一次性的 JSON，把这一次的写超时放宽到盖过单次调用的时限
func (s *Server) waitForTools(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(s.cfg.CallTimeout + 15*time.Second))
		if err != nil && !errors.Is(err, http.ErrNotSupported) {
			log.WarnContext(r.Context(), "放宽写超时失败", "err", err)
		}
		next.ServeHTTP(w, r)
	})
}

func tooManyRequests(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"error":"请求过于频繁，请稍后再试"}`))
}

// bearerToken Authorization 头里的 Bearer 令牌（RFC 6750 §2.1；方案名不分大小写）
func bearerToken(r *http.Request) (string, bool) {
	fields := strings.Fields(r.Header.Get("Authorization"))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
		return "", false
	}
	return fields[1], true
}

// asServiceAccount 核对服务账号的令牌；无效的交给 refused 回答
func (s *Server) asServiceAccount(next, refused http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := bearerToken(r)
		account, err := s.cfg.Authenticator.Authenticate(r.Context(), token)
		switch {
		case errors.Is(err, apitoken.ErrInvalidToken):
			refused.ServeHTTP(w, r)
		case err != nil:
			s.unavailable(w, r, err)
		default:
			s.handOver(next, w, r, caller{
				actor:   toolbase.Actor{Kind: toolbase.ActorServiceAccount, UserID: account.UserID, Name: account.Username, Level: account.Level},
				via:     toolbase.ViaToken(account.TokenID),
				rateKey: "token:" + strconv.FormatInt(account.TokenID, 10) + ":" + strconv.FormatInt(account.UserID, 10),
			})
		}
	})
}

// asMember 经 Protect 核对过的：读出这个成员现在的等级
func (s *Server) asMember(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member, err := s.cfg.Programs.CallerFrom(r.Context())
		switch {
		case errors.Is(err, programaccess.ErrNoCaller): // 刚核对完就停用了
			http.Error(w, "the account is not available", http.StatusForbidden)
		case err != nil:
			s.unavailable(w, r, err)
		default:
			s.handOver(next, w, r, memberCaller(member))
		}
	})
}

func memberCaller(member *programaccess.Caller) caller {
	return caller{
		actor:   toolbase.UserActor(member.User.ID, member.User.LabelInside(), member.User.Role),
		via:     toolbase.ViaOAuthClient(member.ProgramID),
		rateKey: "member:" + strconv.FormatInt(member.User.ID, 10),
		member:  true,
	}
}

func (s *Server) handOver(next http.Handler, w http.ResponseWriter, r *http.Request, c caller) {
	c.address = clientip.FromRequest(r, s.cfg.ClientIPHeader)
	next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, c)))
}

// unavailable 这会儿核对不了（库出错）：⛔ 不说成令牌无效，程序会把好好的令牌扔掉。原因只进日志
func (s *Server) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	log.ErrorContext(r.Context(), "校验访问令牌失败", "err", err)
	http.Error(w, "暂时无法验证身份，请稍后重试", http.StatusInternalServerError)
}

// callerNow 工具动手之前再认一次。成员的连权限、账号、等级一起重新看，不靠外面拦过
func (s *Server) callerNow(ctx context.Context) (caller, error) {
	c, ok := ctx.Value(callerKey{}).(caller)
	if !ok {
		return caller{}, errNoCaller
	}
	if !c.member {
		return c, nil
	}
	member, err := s.cfg.Programs.CallerFrom(ctx)
	if err != nil {
		return caller{}, err
	}
	now := memberCaller(member)
	now.address = c.address
	return now, nil
}
