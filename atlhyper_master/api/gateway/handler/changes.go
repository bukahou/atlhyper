package handler

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

const (
	changesDefaultWindow = 24 * time.Hour
	changesDefaultLimit  = 50
	changesMaxLimit      = 200
)

// maxChangesOffset 翻页最多往前翻到第几行（保留期 30 天内够用；每次都从最新的一条取起）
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
	out, err := h.svc.ListChangeRows(r.Context(), in)
	if err != nil {
		WriteInternalError(w, "读取变更失败", err)
		return
	}
	names := middleware.NamesForPages(r.Context())
	nameActors(out.Rows, names)
	for _, day := range out.Days {
		nameActors(day.Rows, names)
		nameActors(day.Routine, names)
	}
	out.Window = model.WindowBetween(in.From, in.To)
	writeJSON(w, http.StatusOK, out)
}

func nameActors(rows []model.ChangeRow, names func(string) string) {
	for i := range rows {
		for j := range rows[i].Items {
			rows[i].Items[j].Actor = names(rows[i].Items[j].Actor)
		}
	}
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
	in.WithoutRoutine = q.Get("without_routine") == "true"
	if q.Get("by_day") == "true" {
		zone, ok := viewerZone(r)
		if !ok {
			return in, ErrBadTimeZone.Error()
		}
		in.Zone = zone
	}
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
			if !slices.Contains(changes.Kinds, k) {
				return in, "kinds 里有不认识的种类：" + k
			}
			in.Kinds = append(in.Kinds, k)
		}
	}
	return in, ""
}
