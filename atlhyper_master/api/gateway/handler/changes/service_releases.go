package changes

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/shared/model"
)

// ServiceReleasesReader 服务的发布与前后对比（releasecompare.Comparer 满足）
type ServiceReleasesReader interface {
	ServiceReleases(ctx context.Context, clusterID, namespace, name string, from, to time.Time) (*model.ServiceReleases, error)
}

// ServiceReleasesHandler GET /api/v2/observe/services/{namespace}/{name}/releases
type ServiceReleasesHandler struct {
	svc ServiceReleasesReader
	now func() time.Time
}

// NewServiceReleasesHandler 创建 Handler
func NewServiceReleasesHandler(svc ServiceReleasesReader) *ServiceReleasesHandler {
	return &ServiceReleasesHandler{svc: svc, now: time.Now}
}

// List 时间窗与服务详情同一种写法（time_range，或成对的 start_time / end_time；from / to 由 WithFromTo 换成后者），默认最近 15 分钟
func (h *ServiceReleasesHandler) List(w http.ResponseWriter, r *http.Request) {
	clusterID, ns, name := handler.ClusterIDFromQuery(r), r.PathValue("namespace"), r.PathValue("name")
	if clusterID == "" || ns == "" || name == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "要带 cluster_id、命名空间与服务名")
		return
	}
	from, to, ok := h.window(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "时间窗写法不对")
		return
	}
	out, err := h.svc.ServiceReleases(r.Context(), clusterID, ns, name, from, to)
	switch {
	case errors.Is(err, releasecompare.ErrNoSnapshot):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个集群还没有数据")
	case err != nil:
		handler.WriteInternalError(w, "读取服务的发布失败", err)
	default:
		handler.WriteJSON(w, http.StatusOK, out)
	}
}

func (h *ServiceReleasesHandler) window(r *http.Request) (from, to time.Time, ok bool) {
	q := r.URL.Query()
	now := h.now().UTC()
	if start, end := q.Get("start_time"), q.Get("end_time"); start != "" || end != "" {
		from, err1 := time.Parse(time.RFC3339, start)
		to, err2 := time.Parse(time.RFC3339, end)
		if err1 != nil || err2 != nil || !from.Before(to) || to.Sub(from) > handler.MaxTimeWindow {
			return time.Time{}, time.Time{}, false
		}
		return from.UTC(), to.UTC(), true
	}
	tr := q.Get("time_range")
	if tr == "" {
		tr = "15m"
	}
	minutes, valid := apmwindow.ParseMinutes(tr)
	if !valid {
		return time.Time{}, time.Time{}, false
	}
	return now.Add(-time.Duration(minutes) * time.Minute), now, true
}
