package infra

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/model/machine"
)

var machinesLog = logger.Module("MachinesHandler")

const maxMachineBody = 16 << 10

// 名字不行的几种（出错响应的 problem）
const (
	machineNameInvalid = "invalid"
	machineNameTaken   = "taken"
	machineTooMany     = "too_many"
)

// collectProblem 收什么写得不对的几种（出错响应的 problem；是哪一条路径在 params.path）
func collectProblem(err error) string {
	switch {
	case errors.Is(err, machines.ErrFilePath):
		return "file_path"
	case errors.Is(err, machines.ErrFileNotForLog):
		return "file_not_log"
	case errors.Is(err, machines.ErrTooManyFiles):
		return "too_many_files"
	}
	return "log_level"
}

// MachineQuery 看：列表与详情
type MachineQuery interface {
	ListMachines(ctx context.Context, clusterID string) (*model.MachineList, error)
	GetMachine(ctx context.Context, id string) (*model.MachineDetail, error)
}

// MachineOps 登记、改、换令牌、吊销（machines.Service 满足）
type MachineOps interface {
	Add(ctx context.Context, clusterID, name string, sometimesOff bool, collect machines.Collect, by string) (machines.Machine, string, error)
	SetSometimesOff(ctx context.Context, id string, sometimesOff bool) (machines.Machine, error)
	SetCollect(ctx context.Context, id string, collect machines.Collect) (machines.Machine, error)
	RotateToken(ctx context.Context, id string) (machines.Machine, string, error)
	Revoke(ctx context.Context, id string) (machines.Machine, error)
	// SetItemQuiet 机器上的一样东西不提醒，或重新提醒
	SetItemQuiet(ctx context.Context, id string, item database.MachineItemRef, quiet bool) (machines.Machine, error)
	// UpdateProgram、UpdateAllPrograms 叫一台、一个集群下面的全部换成主控带着的那一版，一台一台来；SetAutoUpdate 主控升级之后自己换
	UpdateProgram(ctx context.Context, id, by string) (machines.Machine, error)
	UpdateAllPrograms(ctx context.Context, clusterID, by string) (int, error)
	SetAutoUpdate(ctx context.Context, clusterID string, on bool) error
}

// MachinesHandler 不在 K8s 里的机器
type MachinesHandler struct {
	query MachineQuery
	ops   MachineOps
}

// NewMachinesHandler 创建 MachinesHandler
func NewMachinesHandler(query MachineQuery, ops MachineOps) *MachinesHandler {
	return &MachinesHandler{query: query, ops: ops}
}

func collectOf(c model.MachineCollect) machines.Collect {
	return machines.Collect{Logs: machines.LogLevel(c.Logs), Docker: c.Docker, Files: c.Files, Apps: c.Apps, NoPrograms: c.Programs != nil && !*c.Programs}
}

// List GET /api/v2/machines?cluster_id=
func (h *MachinesHandler) List(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	out, err := h.query.ListMachines(r.Context(), clusterID)
	if err != nil {
		h.fail(w, err)
		return
	}
	for i := range out.Machines {
		hideMaker(r, &out.Machines[i])
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// Get GET /api/v2/machines/{id}
func (h *MachinesHandler) Get(w http.ResponseWriter, r *http.Request) {
	out, err := h.query.GetMachine(r.Context(), r.PathValue("id"))
	switch {
	case err != nil:
		h.fail(w, err)
	case out == nil:
		h.fail(w, database.ErrMachineNotFound)
	default:
		hideMaker(r, &out.Machine)
		handler.WriteJSON(w, http.StatusOK, out)
	}
}

// hideMaker 「谁建的」与变更记录的操作人同一条权限
func hideMaker(r *http.Request, m *model.MachineView) {
	if !handler.CanSeeOperators(r) {
		m.CreatedBy = ""
		if m.Program.Update != nil {
			m.Program.Update.By = ""
		}
	}
}

// Add POST /api/v2/machines：登记一台，令牌只在这一次响应里
func (h *MachinesHandler) Add(w http.ResponseWriter, r *http.Request) {
	var in model.MachineAddInput
	if !decodeMachine(w, r, &in) {
		return
	}
	by, _ := middleware.GetActorName(r.Context())
	m, token, err := h.ops.Add(r.Context(), in.ClusterID, in.Name, in.SometimesOff, collectOf(in.Collect), by)
	if err != nil {
		h.fail(w, err)
		return
	}
	middleware.RecordAuditCluster(r.Context(), m.ClusterID)
	middleware.RecordAuditTarget(r.Context(), "", m.Name)
	h.writeIssued(w, r, http.StatusCreated, m, token)
}

// Update PUT /api/v2/machines/{id}：一次改一样，平时会不会关机，或收什么
func (h *MachinesHandler) Update(w http.ResponseWriter, r *http.Request) {
	var in model.MachineUpdateInput
	if !decodeMachine(w, r, &in) {
		return
	}
	switch id := r.PathValue("id"); {
	case (in.SometimesOff == nil) == (in.Collect == nil):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "sometimesOff 与 collect 要正好写一样")
	case in.Collect != nil && in.Collect.Programs == nil:
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "collect 里没有写 programs：要写明每个程序的用量读不读")
	case in.Collect != nil:
		h.done(w, r)(h.ops.SetCollect(r.Context(), id, collectOf(*in.Collect)))
	default:
		h.done(w, r)(h.ops.SetSometimesOff(r.Context(), id, *in.SometimesOff))
	}
}

// SetItemQuiet PUT /api/v2/machines/{id}/items/quiet：机器上的一个脚本不提醒，或重新提醒
func (h *MachinesHandler) SetItemQuiet(w http.ResponseWriter, r *http.Request) {
	var in model.MachineItemQuietInput
	if !decodeMachine(w, r, &in) {
		return
	}
	if in.Quiet == nil || in.Kind == "" || in.Name == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 kind、name 或 quiet")
		return
	}
	h.done(w, r)(h.ops.SetItemQuiet(r.Context(), r.PathValue("id"), database.MachineItemRef{Kind: in.Kind, Name: in.Name, Owner: in.User}, *in.Quiet))
}

// RotateToken POST /api/v2/machines/{id}/token：换一枚令牌，旧的当场作废
func (h *MachinesHandler) RotateToken(w http.ResponseWriter, r *http.Request) {
	m, token, err := h.ops.RotateToken(r.Context(), r.PathValue("id"))
	if err != nil {
		h.fail(w, err)
		return
	}
	middleware.RecordAuditCluster(r.Context(), m.ClusterID)
	middleware.RecordAuditTarget(r.Context(), "", m.Name)
	h.writeIssued(w, r, http.StatusOK, m, token)
}

// Remove DELETE /api/v2/machines/{id}：吊销并从列表拿掉
func (h *MachinesHandler) Remove(w http.ResponseWriter, r *http.Request) {
	h.done(w, r)(h.ops.Revoke(r.Context(), r.PathValue("id")))
}

// UpdateProgram POST /api/v2/machines/{id}/program/update：叫这一台换成主控带着的那一版
func (h *MachinesHandler) UpdateProgram(w http.ResponseWriter, r *http.Request) {
	by, _ := middleware.GetActorName(r.Context())
	h.done(w, r)(h.ops.UpdateProgram(r.Context(), r.PathValue("id"), by))
}

// UpdateAllPrograms POST /api/v2/machines/programs/update：一个集群下面能换的全部，一台成了再换下一台
func (h *MachinesHandler) UpdateAllPrograms(w http.ResponseWriter, r *http.Request) {
	var in model.MachineUpdateAllInput
	if !decodeMachine(w, r, &in) {
		return
	}
	if in.ClusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 clusterId")
		return
	}
	by, _ := middleware.GetActorName(r.Context())
	n, err := h.ops.UpdateAllPrograms(r.Context(), in.ClusterID, by)
	if err != nil {
		h.fail(w, err)
		return
	}
	middleware.RecordAuditCluster(r.Context(), in.ClusterID)
	handler.WriteJSON(w, http.StatusOK, model.MachineUpdateAllResult{Queued: n})
}

// SetAutoUpdate PUT /api/v2/machines/programs/auto-update
func (h *MachinesHandler) SetAutoUpdate(w http.ResponseWriter, r *http.Request) {
	var in model.MachineAutoUpdateInput
	if !decodeMachine(w, r, &in) {
		return
	}
	if in.ClusterID == "" || in.Enabled == nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 clusterId 或 enabled")
		return
	}
	if err := h.ops.SetAutoUpdate(r.Context(), in.ClusterID, *in.Enabled); err != nil {
		h.fail(w, err)
		return
	}
	middleware.RecordAuditCluster(r.Context(), in.ClusterID)
	w.WriteHeader(http.StatusNoContent)
}

func (h *MachinesHandler) done(w http.ResponseWriter, r *http.Request) func(machines.Machine, error) {
	return func(m machines.Machine, err error) {
		if err != nil {
			h.fail(w, err)
			return
		}
		middleware.RecordAuditCluster(r.Context(), m.ClusterID)
		middleware.RecordAuditTarget(r.Context(), "", m.Name)
		w.WriteHeader(http.StatusNoContent)
	}
}

// writeIssued 带令牌的响应：不许浏览器、中间的代理存下来
func (h *MachinesHandler) writeIssued(w http.ResponseWriter, r *http.Request, status int, m machines.Machine, token string) {
	detail, err := h.query.GetMachine(r.Context(), m.ID)
	if err != nil || detail == nil {
		machinesLog.Warn("写入成功，但读回这台机器失败", "machine", m.Name, "err", err)
		detail = &model.MachineDetail{Machine: model.MachineView{ID: m.ID, Name: m.Name, State: model.MachineWaiting}}
	}
	w.Header().Set("Cache-Control", "no-store")
	handler.WriteJSON(w, status, model.MachineIssued{Machine: detail.Machine, Token: token})
}

func decodeMachine(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMachineBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求体读不懂")
		return false
	}
	return true
}

func (h *MachinesHandler) fail(w http.ResponseWriter, err error) {
	name := func(problem string, status int) {
		handler.WriteJSON(w, status, handler.FieldError{Error: err.Error(), Code: handler.CodeInvalidParams, Field: "name", Problem: problem})
	}
	var collect *machines.CollectError
	switch {
	case errors.As(err, &collect):
		handler.WriteJSON(w, http.StatusBadRequest, handler.FieldError{Error: err.Error(), Code: handler.CodeInvalidParams, Field: "collect", Problem: collectProblem(collect.Err), Params: map[string]any{"path": collect.Path}})
	case errors.Is(err, machine.ErrInvalidName):
		name(machineNameInvalid, http.StatusBadRequest)
	case errors.Is(err, machines.ErrNameTaken):
		name(machineNameTaken, http.StatusConflict)
	case errors.Is(err, database.ErrMachineLimitReached):
		name(machineTooMany, http.StatusConflict)
	case errors.Is(err, machines.ErrNoCluster):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "没有这个集群")
	case errors.Is(err, machines.ErrCannotUpdate), errors.Is(err, machines.ErrNothingToUpdate):
		handler.WriteViewError(w, http.StatusConflict, handler.CodeCannotUpdate, err.Error())
	case errors.Is(err, database.ErrMachineItemNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这台机器上没有这一样")
	case errors.Is(err, database.ErrMachineNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "没有这台机器")
	default:
		machinesLog.Error("外面的机器：处理失败", "err", err)
		handler.WriteError(w, http.StatusInternalServerError, "处理失败")
	}
}
