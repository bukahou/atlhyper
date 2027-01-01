package code

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/shared/model"
)

// CodeLocate 出错的地方到代码、片段、提交、修改历史（codelocate.Locator 满足）
type CodeLocate interface {
	LocateError(ctx context.Context, q codelocate.ErrorQuery) (*model.ErrorCodeView, error)
	Snippet(ctx context.Context, t codelocate.CodeTarget, path string, line, before, after int) (*codelocate.CodeRead[model.CodeSnippet], error)
	CommitDetail(ctx context.Context, t codelocate.CodeTarget, sha string) (*codelocate.CodeRead[model.CodeCommitDetail], error)
	PathHistory(ctx context.Context, t codelocate.CodeTarget, path string, limit int) (*codelocate.CodeRead[model.CodePathHistory], error)
	FixLines(ctx context.Context, fixes []model.InvestigationCodeFix) codelocate.FixRead
}

// CodeLocateHandler 都要 code.read（1 级）；调用栈与样例另按 traces.read 判。私有仓库的片段与提交改动每次记审计（只记仓库、提交、路径与行，⛔ 不记代码）
type CodeLocateHandler struct {
	svc CodeLocate
	now func() time.Time
}

// NewCodeLocateHandler 创建；svc 为 nil 时接口 404
func NewCodeLocateHandler(svc CodeLocate) *CodeLocateHandler {
	return &CodeLocateHandler{svc: svc, now: time.Now}
}

// 片段默认前后几行
const snippetDefaultAround = 8

func (h *CodeLocateHandler) ready(w http.ResponseWriter) bool {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "定位到代码没有接上")
		return false
	}
	return true
}

// ErrorCode GET /api/v2/errors/{fingerprint}/code?cluster_id&since|from&to — 一种错误的代码位置与新旧判断（与错误详情同一个时间段）
func (h *CodeLocateHandler) ErrorCode(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	from, to, err := errorsWindowAt(r, h.now())
	if err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return
	}
	v, err := h.svc.LocateError(r.Context(), codelocate.ErrorQuery{ClusterID: clusterID, Fingerprint: r.PathValue("fingerprint"), From: from, To: to,
		CanReadContent: handler.CallerCan(r, middleware.PermTracesRead), EpisodeReleases: true})
	if errors.Is(err, codelocate.ErrServiceNotFound) {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "定位到代码没有接上")
		return
	}
	if err != nil {
		writeErrorGroupsError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, v)
}

// codeTarget 按服务问的参数：cluster_id、namespace、service、env（可选：不带 = 没说哪个环境，带空值 = 没报环境的那一个）、revision（可选）
func codeTarget(w http.ResponseWriter, r *http.Request) (codelocate.CodeTarget, bool) {
	q := r.URL.Query()
	t := codelocate.CodeTarget{ClusterID: handler.ClusterIDFromQuery(r), Namespace: q.Get("namespace"), Service: q.Get("service"), Revision: q.Get("revision")}
	env, ok := handler.EnvParam(r)
	if t.ClusterID == "" || t.Service == "" || !ok || len(t.Namespace) > handler.MaxNamespaceParamLen || len(t.Service) > 255 || len(t.Revision) > 40 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 cluster_id 或 service，或参数太长")
		return t, false
	}
	t.Env = env
	return t, true
}

func intParam(r *http.Request, name string, def int) (int, bool) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return def, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// writeCodeReadError 读代码出错 → 状态码与原因代码
func writeCodeReadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, codelocate.ErrServiceNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个集群里没见过这个服务，也没有它的登记")
	case errors.Is(err, codelocate.ErrEnvironmentRequired):
		handler.WriteViewError(w, http.StatusConflict, handler.CodeEnvironmentRequired, "这个服务在几个环境里跑的代码不一样，要用 env 说看哪一个")
	case errors.Is(err, codelocate.ErrEnvironmentUnknown):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeEnvironmentUnknown, "见过这个服务，但不在给的环境里")
	case errors.Is(err, codelocate.ErrFileTooLarge):
		handler.WriteViewError(w, http.StatusConflict, handler.CodeFileTooLarge, "有这个文件，但太大没有读")
	case errors.Is(err, codelocate.ErrCodeNotReadable):
		handler.WriteViewError(w, http.StatusConflict, handler.CodeCodeNotReadable, "这个服务的代码读不了")
	case errors.Is(err, codelocate.ErrRevisionUnknown):
		handler.WriteViewError(w, http.StatusConflict, handler.CodeRevisionUnknown, "不知道线上的提交，或给的提交不是这个服务跑过的")
	case errors.Is(err, codelocate.ErrInvalidPath):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "路径、行或提交号不合格")
	case errors.Is(err, codelocate.ErrCodeNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "仓库里没有")
	case errors.Is(err, codelocate.ErrCodeHostLimited):
		handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeCodeHostLimited, "GitHub 限流中，稍后再试")
	default:
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "读 GitHub 没成功")
	}
}

// auditPrivate 私有仓库的代码：记一条审计（目标写仓库与「提交:路径#行」，⛔ 不记代码原文）
func auditPrivate(r *http.Request, clusterID, repo, target string) {
	ctx := r.Context()
	middleware.KeepAuditRecord(ctx)
	middleware.RecordAuditCluster(ctx, clusterID)
	middleware.RecordAuditTarget(ctx, repo, target)
}

// Snippet GET /api/v2/code/snippet?…&path&line&before&after — 线上那个提交下一个文件的几行
func (h *CodeLocateHandler) Snippet(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	t, ok := codeTarget(w, r)
	if !ok {
		return
	}
	line, ok1 := intParam(r, "line", 0)
	before, ok2 := intParam(r, "before", snippetDefaultAround)
	after, ok3 := intParam(r, "after", snippetDefaultAround)
	path := r.URL.Query().Get("path")
	if !ok1 || !ok2 || !ok3 || line < 1 || before < 0 || after < 0 || before > codelocate.SnippetMaxAround || after > codelocate.SnippetMaxAround || path == "" || len(path) > 1024 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "path、line 必填；before / after 在 0–30")
		return
	}
	res, err := h.svc.Snippet(r.Context(), t, path, line, before, after)
	if err != nil {
		writeCodeReadError(w, err)
		return
	}
	if res.Private {
		auditPrivate(r, t.ClusterID, res.Repo, res.SHA+":"+res.Value.Path+"#L"+strconv.Itoa(res.Value.StartLine)+"-L"+strconv.Itoa(res.Value.StartLine+max(0, len(res.Value.Lines)-1)))
	}
	handler.WriteJSON(w, http.StatusOK, res.Value)
}

// Commit GET /api/v2/code/commits/{sha}?… — 这个服务的仓库里一个提交改了什么
func (h *CodeLocateHandler) Commit(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	t, ok := codeTarget(w, r)
	if !ok {
		return
	}
	res, err := h.svc.CommitDetail(r.Context(), t, r.PathValue("sha"))
	if err != nil {
		writeCodeReadError(w, err)
		return
	}
	if res.Private {
		auditPrivate(r, t.ClusterID, res.Repo, res.SHA)
	}
	handler.WriteJSON(w, http.StatusOK, res.Value)
}

// History GET /api/v2/code/history?…&path&limit — 以线上提交为起点、改了这个文件或目录的提交
func (h *CodeLocateHandler) History(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	t, ok := codeTarget(w, r)
	if !ok {
		return
	}
	limit, ok := intParam(r, "limit", 20)
	path := r.URL.Query().Get("path")
	if !ok || limit < 1 || limit > codelocate.HistoryMaxLimit || len(path) > 1024 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "limit 在 1–50，path 太长")
		return
	}
	res, err := h.svc.PathHistory(r.Context(), t, path, limit)
	if err != nil {
		writeCodeReadError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, res.Value)
}
