package account

import (
	"context"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/shared/model"
)

// Programs 成员连着的外部程序（auth/programaccess.ProgramAccess 满足）
type Programs interface {
	// Register 挂上程序直接来调的授权端点与发现文件（网关在程序那一侧用，见 api/gateway/program_door.go）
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

func (h *ProgramsHandler) readThenIdentify(w http.ResponseWriter, r *http.Request, into any) (middleware.Principal, bool) {
	return readThenIdentify(w, r, h.sessions, into)
}

// readThenIdentify 先读完请求体，再认一次人；没成时已经写出了回答
func readThenIdentify(w http.ResponseWriter, r *http.Request, verifier middleware.AccessVerifier, into any) (middleware.Principal, bool) {
	if !decode(w, r, into) {
		return middleware.Principal{}, false
	}
	p := middleware.PrincipalNow(r, verifier)
	if p.IsGuest() {
		middleware.WriteSignInRequired(w, p)
		return p, false
	}
	return p, true
}
