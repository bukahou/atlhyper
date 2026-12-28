package mcpserver

import (
	"AtlHyper/common/buildinfo"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/common/logger"
)

var log = logger.Module("MCP")

const (
	defaultRateLimitPerMinute = 120
	defaultMaxResultRunes     = 20000
	defaultMaxBodyBytes       = 256 << 10
	defaultCallTimeout        = 45 * time.Second

	// 审计里的固定取值（由底座的通道表给出，这里只给测试核对）
	auditSource   = "mcp"
	auditAction   = "execute"
	auditResource = "mcp_tool"
)

// startHint 用法说明里先用哪几个工具（清单上有的才点名）
var startHint = toolkit.Mention{Tools: []string{"get_cluster_overview", "get_cluster_risk"}, Text: "想了解集群整体状况先用 %s，再按线索用其他工具深入。"}

// instructionsFor 给客户端模型看的用法说明：点名的工具按这一级的清单（同一级每次逐字相同）
func instructionsFor(offered func(string) bool) string {
	return "AtlHyper 的只读运维查询。" + startHint.Render(offered) +
		"有多个集群时每次调用都要带 cluster_id" + listClustersHint.Render(offered) + "。" +
		resultTextNote + "结果是 JSON 文本；调用失败时结果的 isError 为 true，元数据 atlhyper.io/errorCode 给出失败类别。"
}

// errVerifierUnavailable 暂时无法校验令牌时交给客户端的说明（原因只进日志）
var errVerifierUnavailable = errors.New("暂时无法验证身份，请稍后重试")

// Server MCP 入口
type Server struct {
	cfg     Config
	exposed []string // 开放名单：调用时交给底座（名单外的按没注册拒绝）
	byLevel map[int]*mcp.Server
	noTools *mcp.Server // 等级不在已知范围内的调用者：什么工具也看不到
	handler http.Handler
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
	case cfg.Programs == nil:
		return nil, errors.New("mcpserver: 缺少外部程序的连接")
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

	s := &Server{cfg: cfg, exposed: slices.Clone(exposed), byLevel: make(map[int]*mcp.Server, len(cfg.Levels))}
	s.noTools = s.newProtocolServer(nil)
	for _, level := range cfg.Levels {
		// 这一级的清单由底座给（与对话、分析同一套规则：开放名单 ∩ 看得见 ∩ 至少一种用法不超过 MCP 的上限；枚举已裁、说明写明拿不到什么、
		// 点名的工具都在这份清单上）
		tools, offered, err := exposedFor(cfg.Tools, cfg.Base, exposed, s.allowFor(level))
		if err != nil {
			return nil, fmt.Errorf("mcpserver: %w", err)
		}
		server := s.newProtocolServer(offered)
		for _, t := range tools {
			server.AddTool(t.def, s.callHandler(t.tool))
		}
		s.byLevel[level] = server
	}
	s.handler = s.buildHandler()
	return s, nil
}

// newProtocolServer 一级的协议服务端；用法说明按这一级的清单点名（offered 为 nil = 什么工具也没有）
func (s *Server) newProtocolServer(offered func(string) bool) *mcp.Server {
	return mcp.NewServer(&mcp.Implementation{Name: "atlhyper", Version: s.cfg.Version},
		&mcp.ServerOptions{Instructions: instructionsFor(offered)})
}

func (s *Server) allowFor(level int) toolkit.PermissionCheck {
	return func(permission string) bool { return s.cfg.Allowed(level, permission) }
}

// callHandler 一个工具的 MCP 处理函数：确定集群 → 经底座按调用者当前等级再查权限并执行（底座记审计）→ 结果
func (s *Server) callHandler(tool *toolkit.Tool) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		started := time.Now()
		who, err := s.callerNow(ctx)
		if err != nil {
			// 外面拦过了，走到这里多半是刚停用；没认出来就拒绝，不按匿名执行
			log.WarnContext(ctx, "没认出是谁在调，不执行", "tool", tool.Name(), "err", err)
			return failureResult(CodePermissionDenied, "未识别出调用者"), nil
		}
		c := s.callerOf(req, who)
		res, call, reached, err := s.execute(ctx, tool, c, req.Params.Arguments)
		if err != nil {
			code, message := classifyFailure(err)
			log.Warn("工具调用失败", "tool", tool.Name(), "user_id", who.actor.UserID, logger.KeyActor, who.actor.Name, "cluster", call.ClusterID, "code", code, "err", err)
			if !reached {
				// 没走到底座（参数不是对象、集群不对）：入口自己记这一行，与底座同一个构造函数
				s.recordAudit(ctx, c, call, code, started)
			}
			return failureResult(code, message), nil
		}
		return successResult(res), nil
	}
}

// callerOf 这次调用的调用方：服务账号或成员、经由的令牌或程序、当前的等级、来源地址与客户端
func (s *Server) callerOf(req *mcp.CallToolRequest, who caller) toolbase.Caller {
	c := toolbase.Caller{
		Actor:       who.actor,
		Channel:     toolbase.ChannelMCP,
		Allow:       s.allowFor(who.actor.Level),
		Only:        s.exposed,
		Via:         who.via,
		ResultLimit: s.cfg.MaxResultRunes,
	}
	c.Origin.IP = who.address
	if req.Extra != nil {
		c.Origin.UserAgent = req.Extra.Header.Get("User-Agent")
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
		log.Warn("写审计失败", "tool", call.Name, "user_id", c.Actor.UserID, logger.KeyActor, c.Actor.Name, "err", err)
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

// buildVersion 告诉客户端的服务端版本（与镜像标签一致，见 common/buildinfo）
func buildVersion() string {
	return buildinfo.Version()
}
