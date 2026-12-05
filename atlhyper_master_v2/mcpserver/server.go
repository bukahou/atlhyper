package mcpserver

import (
	"AtlHyper/common/buildinfo"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/httprate"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/auth/apitoken"
	"AtlHyper/common/httpserve"
	"AtlHyper/common/logger"
)

var log = logger.Module("MCP")

const (
	// endpointPath MCP 的 HTTP 路径
	endpointPath = "/mcp"

	defaultRateLimitPerMinute = 120
	defaultMaxResultRunes     = 20000
	defaultMaxBodyBytes       = 256 << 10
	defaultCallTimeout        = 45 * time.Second

	// preAuthRequestsPerMinute 校验令牌之前按对端地址的限流：挡住不带有效令牌的大量请求
	preAuthRequestsPerMinute = 600

	// 审计里的固定取值（由底座的通道表给出，这里只给测试核对）
	auditSource   = "mcp"
	auditAction   = "execute"
	auditResource = "mcp_tool"

	// callerExtraKey 调用者在令牌信息附加字段里的键
	callerExtraKey = "caller"
	// remoteAddrExtraKey 对端地址在令牌信息附加字段里的键（工具处理函数拿不到 *http.Request）
	remoteAddrExtraKey = "remoteAddr"
)

// instructions 给客户端模型看的用法说明
const instructions = "AtlHyper 的只读运维查询。想了解集群整体状况先用 get_cluster_overview 或 get_cluster_risk，" +
	"再按线索用其他工具深入。有多个集群时每次调用都要带 cluster_id（用 list_clusters 查看）。" +
	"结果是 JSON 文本；调用失败时结果的 isError 为 true，元数据 atlhyper.io/errorCode 给出失败类别。"

// errVerifierUnavailable 暂时无法校验令牌时交给客户端的说明（原因只进日志）
var errVerifierUnavailable = errors.New("暂时无法验证身份，请稍后重试")

// Server MCP 入口
type Server struct {
	cfg        Config
	byLevel    map[int]*mcp.Server
	noTools    *mcp.Server // 等级不在已知范围内的调用者：什么工具也看不到
	handler    http.Handler
	httpServer *http.Server
}

// NewServer 创建 MCP 入口：按开放名单与各角色等级备好工具清单
func NewServer(cfg Config) (*Server, error) {
	return newServer(cfg, exposedTools)
}

func newServer(cfg Config, exposed []string) (*Server, error) {
	switch {
	case cfg.Tools == nil:
		return nil, errors.New("mcpserver: 缺少工具注册表")
	case cfg.Base == nil:
		return nil, errors.New("mcpserver: 缺少工具底座")
	case cfg.Authenticator == nil:
		return nil, errors.New("mcpserver: 缺少令牌校验器")
	case cfg.Clusters == nil:
		return nil, errors.New("mcpserver: 缺少集群列表")
	case cfg.Audit == nil:
		return nil, errors.New("mcpserver: 缺少审计")
	case cfg.Allowed == nil:
		return nil, errors.New("mcpserver: 缺少权限判断")
	}
	if cfg.RateLimitPerMinute <= 0 {
		cfg.RateLimitPerMinute = defaultRateLimitPerMinute
	}
	if cfg.MaxResultRunes <= 0 {
		cfg.MaxResultRunes = defaultMaxResultRunes
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = defaultMaxBodyBytes
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = defaultCallTimeout
	}
	if cfg.Version == "" {
		cfg.Version = buildVersion()
	}

	if err := checkExposedTools(cfg.Tools, cfg.Base, exposed); err != nil {
		return nil, fmt.Errorf("mcpserver: %w", err)
	}

	s := &Server{cfg: cfg, byLevel: make(map[int]*mcp.Server, len(cfg.Levels))}
	s.noTools = s.newProtocolServer()
	for _, level := range cfg.Levels {
		server := s.newProtocolServer()
		// 这一级的清单由底座给（与对话、分析同一套规则：看得见 ∩ 至少一种用法不超过 MCP 的上限；枚举已裁、说明写明拿不到什么）
		tools, err := exposedFor(cfg.Tools, cfg.Base, exposed, s.allowFor(level))
		if err != nil {
			return nil, fmt.Errorf("mcpserver: %w", err)
		}
		for _, t := range tools {
			server.AddTool(t.def, s.callHandler(t.tool))
		}
		s.byLevel[level] = server
	}
	s.handler = s.buildHandler()
	return s, nil
}

func (s *Server) newProtocolServer() *mcp.Server {
	return mcp.NewServer(&mcp.Implementation{Name: "atlhyper", Version: s.cfg.Version},
		&mcp.ServerOptions{Instructions: instructions})
}

func (s *Server) allowFor(level int) toolkit.PermissionCheck {
	return func(permission string) bool { return s.cfg.Allowed(level, permission) }
}

// Handler 入口的 HTTP 处理器。
// 顺序：拒绝浏览器跨站请求 → 按对端地址限流 → 令牌校验 → 按令牌限流 → MCP 协议处理（无状态，JSON 响应，请求体有上限）
func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) buildHandler() http.Handler {
	protocol := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		caller, ok := callerFromTokenInfo(auth.TokenInfoFromContext(r.Context()))
		if !ok {
			return s.noTools
		}
		if server, known := s.byLevel[caller.Level]; known {
			return server
		}
		return s.noTools
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: s.cfg.MaxBodyBytes})

	perToken := httprate.Limit(s.cfg.RateLimitPerMinute, time.Minute,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			caller, _ := callerFromTokenInfo(auth.TokenInfoFromContext(r.Context()))
			return "token:" + strconv.FormatInt(caller.TokenID, 10) + ":" + strconv.FormatInt(caller.UserID, 10), nil
		}),
		httprate.WithLimitHandler(tooManyRequests),
	)
	perPeer := httprate.Limit(preAuthRequestsPerMinute, time.Minute,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) { return remoteHost(r), nil }),
		httprate.WithLimitHandler(tooManyRequests),
	)
	bearer := auth.RequireBearerToken(s.verifyToken, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})

	// 没有浏览器客户端：带着别处 Origin 的请求（浏览器里的跨站脚本、DNS 重绑定）一律拒绝
	crossOrigin := http.NewCrossOriginProtection()

	mux := http.NewServeMux()
	mux.Handle(endpointPath, crossOrigin.Handler(perPeer(bearer(perToken(protocol)))))
	return mux
}

func tooManyRequests(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"error":"请求过于频繁，请稍后再试"}`))
}

func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// verifyToken 令牌 → 调用者。无效的令牌回 401；暂时无法校验回 5xx，原因只进日志
func (s *Server) verifyToken(ctx context.Context, token string, r *http.Request) (*auth.TokenInfo, error) {
	caller, err := s.cfg.Authenticator.Authenticate(ctx, token)
	if err != nil {
		if errors.Is(err, apitoken.ErrInvalidToken) {
			return nil, auth.ErrInvalidToken
		}
		log.Error("校验访问令牌失败", "err", err)
		return nil, errVerifierUnavailable
	}
	return &auth.TokenInfo{
		UserID:     strconv.FormatInt(caller.UserID, 10),
		Expiration: caller.ExpiresAt,
		Extra:      map[string]any{callerExtraKey: caller, remoteAddrExtraKey: remoteHost(r)},
	}, nil
}

func callerFromTokenInfo(info *auth.TokenInfo) (apitoken.Caller, bool) {
	if info == nil {
		return apitoken.Caller{}, false
	}
	caller, ok := info.Extra[callerExtraKey].(apitoken.Caller)
	return caller, ok
}

// callHandler 一个工具的 MCP 处理函数：确定集群 → 经底座按调用者当前等级再查权限并执行（底座记审计）→ 结果
func (s *Server) callHandler(tool *toolkit.Tool) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		started := time.Now()
		caller, ok := callerFromTokenInfo(req.Extra.TokenInfo)
		if !ok {
			// 入口顺序保证了走到这里一定有调用者；没有就拒绝，不按匿名执行
			return failureResult(CodePermissionDenied, "未识别出调用者"), nil
		}
		c := s.callerOf(req, caller)
		res, call, reached, err := s.execute(ctx, tool, c, req.Params.Arguments)
		if err != nil {
			code, message := classifyFailure(err)
			log.Warn("工具调用失败", "tool", tool.Name(), "caller", caller.Username, "cluster", call.ClusterID, "code", code, "err", err)
			if !reached {
				// 没走到底座（参数不是对象、集群不对）：入口自己记这一行，与底座同一个构造函数
				s.recordAudit(ctx, c, call, code, started)
			}
			return failureResult(code, message), nil
		}
		return successResult(res), nil
	}
}

// callerOf 这次调用的调用方：服务账号、经由的令牌、它当前的等级、对端地址与客户端
func (s *Server) callerOf(req *mcp.CallToolRequest, caller apitoken.Caller) toolbase.Caller {
	c := toolbase.Caller{
		Actor:       toolbase.Actor{Kind: toolbase.ActorServiceAccount, UserID: caller.UserID, Name: caller.Username, Level: caller.Level},
		Channel:     toolbase.ChannelMCP,
		Allow:       s.allowFor(caller.Level),
		Via:         toolbase.ViaToken(caller.TokenID),
		ResultLimit: s.cfg.MaxResultRunes,
	}
	if req.Extra != nil {
		c.Origin.UserAgent = req.Extra.Header.Get("User-Agent")
		if req.Extra.TokenInfo != nil {
			c.Origin.IP, _ = req.Extra.TokenInfo.Extra[remoteAddrExtraKey].(string)
		}
	}
	return c
}

// execute 拆出集群参数、确定集群，再经底座执行；reached = 走到了底座（审计已由底座记下）
func (s *Server) execute(ctx context.Context, tool *toolkit.Tool, c toolbase.Caller, arguments json.RawMessage) (*toolbase.Result, toolbase.Call, bool, error) {
	call := toolbase.Call{Name: tool.Name()}
	toolArgs, requested, err := splitClusterArgument(arguments, tool.NeedsCluster())
	if err != nil {
		return nil, call, false, err
	}
	call.Params = string(toolArgs)
	if tool.NeedsCluster() {
		if call.ClusterID, err = s.resolveCluster(ctx, requested); err != nil {
			return nil, call, false, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.CallTimeout)
	defer cancel()
	res, err := s.cfg.Base.Invoke(ctx, c, call)
	return res, call, true, err
}

// recordAudit 入口自己判定的失败记一行。写审计失败不影响调用结果，但要留痕
func (s *Server) recordAudit(ctx context.Context, c toolbase.Caller, call toolbase.Call, failureCode string, started time.Time) {
	entry := toolbase.AuditEntry(c, call, toolbase.AuditRecord{Code: failureCode, Status: auditStatus(failureCode), Started: started, Duration: time.Since(started)})
	// 调用方断开不该让这一行丢掉
	if err := s.cfg.Audit.Create(context.WithoutCancel(ctx), entry); err != nil {
		log.Warn("写审计失败", "tool", call.Name, "caller", c.Actor.Name, "err", err)
	}
}

// auditStatus 入口自己的失败类别对应的状态码；其余按底座的规则
func auditStatus(failureCode string) int {
	switch failureCode {
	case CodeClusterRequired, CodeClusterNotFound, CodeNoCluster:
		return http.StatusBadRequest
	}
	return toolbase.AuditStatus(failureCode)
}

// Start 开始监听（确认端口监听成功后返回）
func (s *Server) Start() error {
	s.httpServer = &http.Server{
		Addr:              fmt.Sprintf(":%d", s.cfg.Port),
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// 响应是一次性的 JSON：写超时只需盖过单次工具调用的时限
		WriteTimeout: s.cfg.CallTimeout + 15*time.Second,
	}
	if err := httpserve.Start(s.httpServer, func(err error) { log.Error("服务器错误", "err", err) }); err != nil {
		return fmt.Errorf("启动 MCP 入口: %w", err)
	}
	log.Info("启动服务器", "port", s.cfg.Port, "path", endpointPath)
	return nil
}

// Stop 停止监听
func (s *Server) Stop() error {
	if s.httpServer == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.httpServer.Shutdown(ctx)
}

// buildVersion 告诉客户端的服务端版本（与镜像标签一致，见 common/buildinfo）
func buildVersion() string {
	return buildinfo.Version()
}
