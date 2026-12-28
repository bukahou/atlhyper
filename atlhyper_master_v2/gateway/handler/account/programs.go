package account

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/programaccess"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
)

// Programs 成员连着的外部程序（auth/programaccess.ProgramAccess 满足）
type Programs interface {
	// Register 挂上程序直接来调的授权端点与发现文件（网关在程序那一侧用，见 gateway/program_door.go）
	Register(mux *http.ServeMux)
	Enabled() bool
	Endpoint() string
	Continue(ctx context.Context, handle string, userID int64) (*programaccess.Step, error)
	Allow(ctx context.Context, ticket string, userID int64) (*programaccess.Decision, error)
	Deny(ctx context.Context, ticket string, userID int64) (*programaccess.Decision, error)
	Connections(ctx context.Context, userID int64) ([]programaccess.Connection, error)
	Disconnect(ctx context.Context, userID int64, programID string) error
	DisconnectAll(ctx context.Context, userID int64) error
}

var _ Programs = (*programaccess.ProgramAccess)(nil)

// ProgramsHandler 允许页与「已连接的程序」。
//
// ⚠️ 允许、拒绝、断开都先把请求体读完、再认一次人（PrincipalNow）：中间件认人在读请求体之前，正文传得很慢的一次提交，
// 可以在本人改完密码、退出别的登录之后才点下允许
type ProgramsHandler struct {
	programs Programs
	sessions middleware.AccessVerifier
	// visibleTo 这一级经 MCP 看得到哪几样
	visibleTo func(level int) []model.MCPDataKind
}

// NewProgramsHandler 创建 ProgramsHandler；visibleTo 为 nil = 没有打开 MCP 入口
func NewProgramsHandler(programs Programs, sessions middleware.AccessVerifier, visibleTo func(level int) []model.MCPDataKind) *ProgramsHandler {
	return &ProgramsHandler{programs: programs, sessions: sessions, visibleTo: visibleTo}
}

// ProgramView 一个外部程序
type ProgramView struct {
	// ID 断开时交回来的编号
	ID string `json:"id"`
	// Host 它的主机名：告诉人「这是谁」的是它
	Host string `json:"host"`
	// ClaimedName 它自称的名字，没有核实过；没有时为空
	ClaimedName string `json:"claimedName"`
}

// ConnectedProgramView 允许过、现在还管用的一个程序
type ConnectedProgramView struct {
	ProgramView
	ConnectedAt time.Time `json:"connectedAt"`
	// LastUsedAt 最近一次连接或续期（一直在用的大约每小时更新一次）；null = 还没来取过令牌
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// ProgramsView 我的账号里「已连接的程序」与怎么连
type ProgramsView struct {
	// Enabled 这个安装打开了 MCP 入口；没打开时别的都是空的
	Enabled bool `json:"enabled"`
	// Endpoint 在程序里填的地址
	Endpoint string                 `json:"endpoint"`
	Programs []ConnectedProgramView `json:"programs"`
}

func programView(p programaccess.Program) ProgramView {
	return ProgramView{ID: p.ID, Host: p.Host, ClaimedName: p.ClaimedName}
}

// List 本人已连接的程序
// GET /api/v2/auth/account/programs
func (h *ProgramsHandler) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.programs.Connections(r.Context(), middleware.GetPrincipal(r.Context()).UserID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	view := ProgramsView{Enabled: h.programs.Enabled(), Endpoint: h.programs.Endpoint(), Programs: make([]ConnectedProgramView, 0, len(list))}
	for _, c := range list {
		item := ConnectedProgramView{ProgramView: programView(c.Program), ConnectedAt: c.ConnectedAt.UTC()}
		if !c.LastUsedAt.IsZero() {
			used := c.LastUsedAt.UTC()
			item.LastUsedAt = &used
		}
		view.Programs = append(view.Programs, item)
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "获取成功", "data": view})
}

// DisconnectRequest 断开一个程序
type DisconnectRequest struct {
	ProgramID string `json:"programId"`
}

// Disconnect 断开一个程序：它下一次调用就被拒。没断干净时回 programs_kept，再做一次就行
// POST /api/v2/auth/account/programs/disconnect
func (h *ProgramsHandler) Disconnect(w http.ResponseWriter, r *http.Request) {
	var req DisconnectRequest
	p, ok := h.readThenIdentify(w, r, &req)
	if !ok {
		return
	}
	if req.ProgramID == "" { // 内核对认不出的编号也说成功，漏了编号要说出来
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "没写断开哪一个")
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", programaccess.ProgramHost(req.ProgramID))
	h.disconnected(w, r, h.programs.Disconnect(r.Context(), p.UserID, req.ProgramID))
}

// DisconnectAll 断开全部程序（改密码时没断干净，再来一次用的也是它）
// POST /api/v2/auth/account/programs/disconnect-all
func (h *ProgramsHandler) DisconnectAll(w http.ResponseWriter, r *http.Request) {
	p, ok := h.readThenIdentify(w, r, &struct{}{})
	if !ok {
		return
	}
	h.disconnected(w, r, h.programs.DisconnectAll(r.Context(), p.UserID))
}

func (h *ProgramsHandler) disconnected(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		h.fail(w, r, &model.ProgramsKept{Err: err})
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]string{"message": "已断开"})
}

// ConnectRequest 允许页地址里带来的那一段
type ConnectRequest struct {
	Request string `json:"request"`
}

// ConnectAccount 现在用的是哪个账号
type ConnectAccount struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Level int    `json:"level"`
}

// ConnectPrompt 允许页要给人看的
type ConnectPrompt struct {
	// Ticket 点了之后原样交回来
	Ticket  string         `json:"ticket"`
	Program ProgramView    `json:"program"`
	Account ConnectAccount `json:"account"`
	// CanSee 以这个等级，它经 MCP 看得到哪几样；看不到的不在里面
	CanSee []model.MCPDataKind `json:"canSee"`
	// ReturnsTo 允许之后把结果送去哪个网站；ReturnsToThisComputer = 送去本机的一个程序
	ReturnsTo             string `json:"returnsTo"`
	ReturnsToThisComputer bool   `json:"returnsToThisComputer"`
}

// ConnectStep 接着走的结果：两个恰好一个不为空
type ConnectStep struct {
	// RedirectURL 浏览器要去的地址：以前允许过、还管用的不再问
	RedirectURL string         `json:"redirectUrl,omitempty"`
	Prompt      *ConnectPrompt `json:"prompt,omitempty"`
}

// Continue 允许页打开时：问还是不问、问什么
// POST /api/v2/auth/connect/request
func (h *ProgramsHandler) Continue(w http.ResponseWriter, r *http.Request) {
	var req ConnectRequest
	p, ok := h.readThenIdentify(w, r, &req)
	if !ok {
		return
	}
	step, err := h.programs.Continue(r.Context(), req.Request, p.UserID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := ConnectStep{RedirectURL: step.RedirectURL}
	if step.Prompt != nil {
		out.Prompt = &ConnectPrompt{Ticket: step.Prompt.Ticket, Program: programView(step.Prompt.Program),
			Account: ConnectAccount{ID: p.UserID, Name: p.Name, Level: p.Level}, CanSee: h.visibleTo(p.Level),
			ReturnsTo: step.Prompt.ReturnsTo, ReturnsToThisComputer: step.Prompt.ReturnsToThisComputer}
	}
	writeOnce(w, out)
}

// ConnectDecision 点了允许或拒绝
type ConnectDecision struct {
	Ticket string `json:"ticket"`
	// AccountID 页面上写的是哪个账号；这期间换了账号的要重新看一遍
	AccountID int64 `json:"accountId"`
}

// Allow 点了允许
// POST /api/v2/auth/connect/allow
func (h *ProgramsHandler) Allow(w http.ResponseWriter, r *http.Request) {
	p, ticket, ok := h.decision(w, r)
	if !ok {
		return
	}
	decision, err := h.programs.Allow(r.Context(), ticket, p.UserID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", programaccess.ProgramHost(decision.ProgramID))
	// 认人与记下允许之间，这条登录可能刚好被作废（在别处改了密码、被停用），那时断开已经做过一遍，刚记下的这个没有谁再来断：
	// 再看一次，不在了就收回。作废登录总在断开之前，所以两边不管谁先谁后都不会留下它
	if again := middleware.PrincipalNow(r, h.sessions); again.UserID != p.UserID || again.SessionID != p.SessionID {
		if err := h.programs.Disconnect(r.Context(), p.UserID, decision.ProgramID); err != nil {
			h.fail(w, r, &model.ProgramsKept{Err: err})
			return
		}
		middleware.RecordAuditReason(r.Context(), string(handler.CodeSessionExpired))
		middleware.WriteSignInRequired(w, again)
		return
	}
	writeOnce(w, ConnectStep{RedirectURL: decision.RedirectURL})
}

// Deny 点了拒绝
// POST /api/v2/auth/connect/deny
func (h *ProgramsHandler) Deny(w http.ResponseWriter, r *http.Request) {
	p, ticket, ok := h.decision(w, r)
	if !ok {
		return
	}
	decision, err := h.programs.Deny(r.Context(), ticket, p.UserID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", programaccess.ProgramHost(decision.ProgramID))
	writeOnce(w, ConnectStep{RedirectURL: decision.RedirectURL})
}

func (h *ProgramsHandler) decision(w http.ResponseWriter, r *http.Request) (p middleware.Principal, ticket string, ok bool) {
	var req ConnectDecision
	if p, ok = h.readThenIdentify(w, r, &req); !ok {
		return p, "", false
	}
	if req.AccountID != p.UserID {
		h.fail(w, r, errAccountChanged)
		return p, "", false
	}
	return p, req.Ticket, true
}

// readThenIdentify 先读完请求体，再认一次人；没成时已经写出了回答
func (h *ProgramsHandler) readThenIdentify(w http.ResponseWriter, r *http.Request, into any) (middleware.Principal, bool) {
	if !decode(w, r, into) {
		return middleware.Principal{}, false
	}
	p := middleware.PrincipalNow(r, h.sessions)
	if p.IsGuest() {
		middleware.WriteSignInRequired(w, p)
		return p, false
	}
	return p, true
}

// writeOnce 带着一次性的凭证或授权码：⛔ 不许缓存
func writeOnce(w http.ResponseWriter, step ConnectStep) {
	w.Header().Set("Cache-Control", "no-store")
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "获取成功", "data": step})
}

// errAccountChanged 页面上写的账号与现在登录着的不是同一个
var errAccountChanged = errors.New("页面打开之后换了账号")

// programFailures 连接走不下去的几种 → 状态码、原因代码与说明；页面按代码写自己的话
var programFailures = []struct {
	err     error
	status  int
	code    handler.ViewErrorCode
	message string
}{
	{programaccess.ErrNotEnabled, http.StatusNotFound, handler.CodeNotFound, "这个安装没有打开 MCP 入口"},
	{programaccess.ErrRequestExpired, http.StatusGone, handler.CodeConnectExpired, "这次连接已经过期，请回到程序里重新连接"},
	{programaccess.ErrPromptChanged, http.StatusConflict, handler.CodeConnectPromptChanged, "在这一页停得太久，或内容变了，请重新看一遍"},
	{errAccountChanged, http.StatusConflict, handler.CodeConnectAccountChanged, "这期间换了账号，请重新看一遍"},
	{programaccess.ErrRequestInvalid, http.StatusBadRequest, handler.CodeConnectInvalid, "程序发来的请求不对，或这里不信任它"},
	{programaccess.ErrProgramUnavailable, http.StatusServiceUnavailable, handler.CodeConnectProgramUnavailable, "读不到这个程序的说明，请稍后再试"},
}

func (h *ProgramsHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	for _, f := range programFailures {
		if errors.Is(err, f.err) {
			log.InfoContext(r.Context(), "外部程序的连接没有接着走", "code", string(f.code), "err", err)
			middleware.RecordAuditReason(r.Context(), string(f.code))
			handler.WriteViewError(w, f.status, f.code, f.message)
			return
		}
	}
	var kept *model.ProgramsKept
	if errors.As(err, &kept) {
		WriteFailure(r.Context(), w, err, SignedIn, Rules{})
		return
	}
	log.ErrorContext(r.Context(), "外部程序的连接出错", "err", err)
	middleware.RecordAuditReason(r.Context(), string(handler.CodeInternal))
	handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeInternal, "暂时不可用，请稍后重试")
}
