package handler

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/shared/model"
)

// PlansHandler 方案（A1）：列表、详情、批准并执行、只要方案
type PlansHandler struct {
	planner actions.Planner // nil = 方案功能没有接上（列表为空，写操作 404）
}

// NewPlansHandler 创建方案 Handler
func NewPlansHandler(planner actions.Planner) *PlansHandler {
	return &PlansHandler{planner: planner}
}

// PlanList 方案列表的响应
type PlanList struct {
	// Plans 没结束的全都在（排在前面），已结束的最多 maxFinishedPlans 份
	Plans []*model.ActionPlan `json:"plans"`
	// FinishedOmitted 更早结束、没有列出来的几份
	FinishedOmitted int `json:"finishedOmitted"`
	// Leftover 同一对象上一起事件留下、没有自动改回的方案（按事件查时才有）
	Leftover []*model.ActionPlan `json:"leftover"`
}

// maxFinishedPlans 列表里已结束的方案最多几份
const maxFinishedPlans = 50

// List GET /api/v2/plans?cluster_id=&incident_id=&needs_verification=
func (h *PlansHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clusterID := q.Get("cluster_id")
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	out := PlanList{Plans: []*model.ActionPlan{}, Leftover: []*model.ActionPlan{}}
	toVerify, err := boolQuery(q.Get("needs_verification"))
	if err != nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "needs_verification 只能是 true 或 false")
		return
	}
	if h.planner != nil && toVerify {
		plans, err := h.planner.ListUnverified(r.Context(), clusterID)
		if err != nil {
			WriteError(w, http.StatusInternalServerError, "读取方案失败")
			return
		}
		for _, p := range plans {
			out.Plans = append(out.Plans, redactPlan(r, p))
		}
		WriteJSON(w, http.StatusOK, out)
		return
	}
	if h.planner != nil {
		listing, err := h.planner.ListPlans(r.Context(), clusterID, q.Get("incident_id"), maxFinishedPlans)
		if err != nil {
			WriteError(w, http.StatusInternalServerError, "读取方案失败")
			return
		}
		out.FinishedOmitted = listing.FinishedOmitted
		for _, p := range listing.Plans {
			out.Plans = append(out.Plans, redactPlan(r, p))
		}
		for _, p := range listing.Leftover {
			out.Leftover = append(out.Leftover, redactPlan(r, p))
		}
	}
	WriteJSON(w, http.StatusOK, out)
}

// maxPlanCreateBody 手动建方案的请求体上限
const maxPlanCreateBody = 16 << 10

// Create POST /api/v2/plans：手动建一个待批准的方案（建的人取自登录主体）
func (h *PlansHandler) Create(w http.ResponseWriter, r *http.Request) {
	if h.planner == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "方案功能没有接上")
		return
	}
	var in model.PlanCreateRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPlanCreateBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || in.ClusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "请求体不合格（要 clusterId 与 change）")
		return
	}
	if in.Change.Kind == model.ChangeCaptureProfile {
		// 抓剖析只由规则建（服务慢而 CPU 不高时）；人想抓去服务详情的剖析页签
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "capture_profile 不能手动建方案，请在服务详情的剖析页签里抓")
		return
	}
	// 对象在请求体里：与容量页建方案（路径上的命名空间 + 类型/名字）同一种写法交给审计
	middleware.RecordAuditTarget(r.Context(), in.Change.Target.Namespace, strings.ToLower(in.Change.Target.Kind)+"/"+in.Change.Target.Name)
	plan, err := h.planner.ProposeChange(r.Context(), in.ClusterID, model.PlanSourceManual, in.Change, recordedActor(r))
	if errors.Is(err, model.ErrPlanInvalid) {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
		return
	}
	if errors.Is(err, model.ErrPlanOwnWorkload) {
		WriteViewError(w, http.StatusConflict, CodeOwnWorkload, err.Error())
		return
	}
	if err != nil {
		WriteInternalError(w, "建方案失败", err)
		return
	}
	WriteJSON(w, http.StatusCreated, redactPlan(r, plan))
}

// Get GET /api/v2/plans/{id}
func (h *PlansHandler) Get(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, func(id string) (*model.ActionPlan, error) { return h.planner.Get(r.Context(), id) })
}

// Approve POST /api/v2/plans/{id}/approve：批准并执行（批准的人取自登录主体）。
// 下发的指令编号记进这次请求的审计：指令后来失败时，审计里这一行跟着显示失败；批准那一刻缺的几项（自动执行要的）一并记进审计。
// 指令没能下发（方案已记失败、代码 not_issued）：指令历史里没有这条指令，审计记失败、不带指令号
func (h *PlansHandler) Approve(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, func(id string) (*model.ActionPlan, error) {
		p := middleware.GetPrincipal(r.Context())
		plan, err := h.planner.Approve(r.Context(), id, model.PlanActor{UserID: p.UserID, Name: recordedActor(r)})
		if err == nil && plan.ApprovalGaps != nil {
			if b, merr := json.Marshal(plan.ApprovalGaps); merr == nil {
				middleware.RecordAuditPlanGaps(r.Context(), string(b)) // 批准那一刻缺的几项（人批准照常执行）
			}
		}
		if err == nil && plan.NotIssued() {
			middleware.RecordAuditOutcome(r.Context(), false)
		} else if err == nil {
			for _, st := range plan.Steps {
				if st.Status == model.PlanExecuting && st.CommandID != "" {
					middleware.RecordCommandID(r.Context(), st.CommandID)
				}
			}
		}
		return plan, err
	})
}

// Keep POST /api/v2/plans/{id}/keep：只要方案，不执行
func (h *PlansHandler) Keep(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, func(id string) (*model.ActionPlan, error) { return h.planner.Keep(r.Context(), id, recordedActor(r)) })
}

// Withdraw POST /api/v2/plans/{id}/withdraw：撤回批准了、指令还没被 Agent 取走的方案；已被取走时 409 plan_command_taken
func (h *PlansHandler) Withdraw(w http.ResponseWriter, r *http.Request) {
	h.reply(w, r, func(id string) (*model.ActionPlan, error) {
		return h.planner.Withdraw(r.Context(), id, recordedActor(r))
	})
}

// maxPlanVerifyBody 核实的请求体上限
const maxPlanVerifyBody = 4 << 10

// Verify POST /api/v2/plans/{id}/verify：有人去集群里核实过了，写下实际生效了没有与看到了什么（核实的人取自登录主体）；
// 现在不用核实时 409 plan_not_to_verify
func (h *PlansHandler) Verify(w http.ResponseWriter, r *http.Request) {
	var in model.PlanVerifyRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPlanVerifyBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "请求体不合格（要 outcome 与 note）")
		return
	}
	h.reply(w, r, func(id string) (*model.ActionPlan, error) {
		return h.planner.Verify(r.Context(), id, recordedActor(r), in)
	})
}

// boolQuery 布尔的查询参数；不带为 false
func boolQuery(v string) (bool, error) {
	if v == "" {
		return false, nil
	}
	return strconv.ParseBool(v)
}

// actorOf 页面上才看得到的「谁」（设置是谁改的、复盘是谁确认的）。会给到模型、通知的用 recordedActor
func actorOf(r *http.Request) string {
	if name, ok := middleware.GetActorName(r.Context()); ok && name != "" {
		return name
	}
	return "unknown"
}

// recordedActor 记进库里、之后会给到模型与通知的「谁」（方案、调查）：没有名字的人是编号，网页的接口交出去时换成邮箱
func recordedActor(r *http.Request) string {
	if p := middleware.GetPrincipal(r.Context()); !p.IsGuest() && p.OutsideName != "" {
		return p.OutsideName
	}
	return "unknown"
}

func (h *PlansHandler) reply(w http.ResponseWriter, r *http.Request, do func(id string) (*model.ActionPlan, error)) {
	id := r.PathValue("id")
	if id == "" || len(id) > 64 {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "方案编号不对")
		return
	}
	if h.planner == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, model.ErrPlanNotFound.Error())
		return
	}
	plan, err := do(id)
	switch {
	case errors.Is(err, model.ErrPlanNotFound):
		WriteViewError(w, http.StatusNotFound, CodeNotFound, err.Error())
	case errors.Is(err, model.ErrPlanState):
		WriteViewError(w, http.StatusConflict, CodePlanState, err.Error())
	case errors.Is(err, model.ErrPlanExpired):
		WriteViewError(w, http.StatusConflict, CodePlanExpired, err.Error())
	case errors.Is(err, model.ErrPlanSuperseded):
		WriteViewError(w, http.StatusConflict, CodePlanSuperseded, err.Error())
	case errors.Is(err, model.ErrPlanIncidentRecovered):
		WriteViewError(w, http.StatusConflict, CodePlanIncidentRecovered, err.Error())
	case errors.Is(err, model.ErrPlanIncidentChanged):
		WriteViewError(w, http.StatusConflict, CodePlanIncidentChanged, err.Error())
	case errors.Is(err, model.ErrPlanCommandTaken):
		WriteViewError(w, http.StatusConflict, CodePlanCommandTaken, err.Error())
	case errors.Is(err, model.ErrPlanNotToVerify):
		WriteViewError(w, http.StatusConflict, CodePlanNotToVerify, err.Error())
	case errors.Is(err, model.ErrPlanVerifyInvalid):
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrPlanTargetBusy):
		WriteViewError(w, http.StatusConflict, CodeTargetBusy, err.Error())
	case errors.Is(err, model.ErrPlanArgoManaged):
		WriteViewError(w, http.StatusConflict, CodeArgoManaged, err.Error())
	case errors.Is(err, model.ErrPlanHPAManaged):
		WriteViewError(w, http.StatusConflict, CodeHPAManaged, err.Error())
	case errors.Is(err, model.ErrPlanOwnWorkload):
		WriteViewError(w, http.StatusConflict, CodeOwnWorkload, err.Error())
	case errors.Is(err, model.ErrPlanTargetMissing):
		WriteViewError(w, http.StatusConflict, CodeTargetMissing, err.Error())
	case errors.Is(err, model.ErrPlanTargetReplaced):
		WriteViewError(w, http.StatusConflict, CodeTargetReplaced, err.Error())
	case errors.Is(err, model.ErrPlanResultPending):
		WriteViewError(w, http.StatusServiceUnavailable, CodePlanResultPending, model.ErrPlanResultPending.Error())
	case err != nil:
		WriteError(w, http.StatusInternalServerError, "处理方案失败")
	default:
		WriteJSON(w, http.StatusOK, redactPlan(r, plan))
	}
}

// redactPlan 按看的人的权限裁掉操作人、AI 写的标题与理由、抓剖析的结论（含函数名）
func redactPlan(r *http.Request, p *model.ActionPlan) *model.ActionPlan {
	return p.WithOperatorNames(middleware.NamesForPages(r.Context())).Redacted(CanSeeOperators(r), CanSeeAIReasoning(r), callerCan(r, middleware.PermProfilesRead))
}

// RequesterOf 登录主体作为 AI 调用的下发者（审计与指令历史里的「谁」）；没识别出用户时按 AtlHyper 自己记
func RequesterOf(r *http.Request) toolbase.Actor {
	p := middleware.GetPrincipal(r.Context())
	return toolbase.UserActor(p.UserID, p.Name, p.Level)
}
