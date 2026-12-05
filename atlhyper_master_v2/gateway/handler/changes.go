package handler

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service"
)

const (
	changesDefaultWindow = 24 * time.Hour
	changesDefaultLimit  = 50
	changesMaxLimit      = 200
)

// changeKinds 可以筛选的种类
var changeKinds = map[string]bool{
	changes.KindRollout: true, changes.KindScale: true, changes.KindConfigChanged: true,
	changes.KindCronJobStarted: true, changes.KindJobFinished: true,
	changes.KindNodeCordoned: true, changes.KindNodeUncordoned: true, changes.KindCommand: true,
	changes.KindPlanExecuted: true, changes.KindPlanRolledBack: true, changes.KindSettingChanged: true,
}

// maxChangesOffset 翻页最多往前翻到第几条（保留期 30 天内够用；每个来源要取 offset+limit 条）
const maxChangesOffset = 5000

// ChangesHandler GET /api/v2/changes
type ChangesHandler struct {
	svc service.QueryChanges
	now func() time.Time
}

// NewChangesHandler 创建变更时间线 Handler
func NewChangesHandler(svc service.QueryChanges) *ChangesHandler {
	return &ChangesHandler{svc: svc, now: time.Now}
}

// List 变更时间线；操作人只给有指令历史权限的人
func (h *ChangesHandler) List(w http.ResponseWriter, r *http.Request) {
	in, msg := h.parseQuery(r)
	if msg != "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, msg)
		return
	}
	in.WithActor = CanSeeOperators(r)
	in.WithAudit = CanReadAudit(r)
	out, err := h.svc.ListChanges(r.Context(), in)
	if err != nil {
		WriteInternalError(w, "读取变更失败", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *ChangesHandler) parseQuery(r *http.Request) (model.ChangeListQuery, string) {
	q := r.URL.Query()
	in := model.ChangeListQuery{ClusterID: ClusterIDFromQuery(r), Limit: changesDefaultLimit}
	if in.ClusterID == "" {
		return in, "缺少 cluster_id"
	}
	// 单个对象（抽屉、服务详情）不给时间窗时取整个保留期
	window := changesDefaultWindow
	if q.Get("entity") != "" {
		window = changes.Keep
	}
	from, to, err := ParseTimeWindow(r, window, h.now())
	if err != nil {
		return in, err.Error()
	}
	in.From, in.To = from, to
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > changesMaxLimit {
			return in, "limit 要在 1 到 200 之间"
		}
		in.Limit = n
	}
	if s := q.Get("offset"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 || n > maxChangesOffset {
			return in, "offset 要在 0 到 5000 之间"
		}
		in.Offset = n
	}
	if s := q.Get("entity"); s != "" {
		if _, kind, name := aiops.SplitEntityKey(s); kind == "" || name == "" {
			return in, "entity 要写成 namespace/type/name"
		}
		in.EntityKey = s
	}
	in.Namespace = q.Get("namespace")
	if s := q.Get("origins"); s != "" {
		for _, o := range strings.Split(s, ",") {
			if !slices.Contains(changes.Origins, o) {
				return in, "origins 里有不认识的来源：" + o
			}
			in.Origins = append(in.Origins, o)
		}
	}
	if s := q.Get("kinds"); s != "" {
		in.Kinds = []string{}
		for _, k := range strings.Split(s, ",") {
			if !changeKinds[k] {
				return in, "kinds 里有不认识的种类：" + k
			}
			in.Kinds = append(in.Kinds, k)
		}
	}
	return in, ""
}
