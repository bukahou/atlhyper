// atlhyper_master_v2/gateway/handler/slo_targets.go
// SLO 目标写入 Handler 方法
package slo

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
)

// ==================== 目标管理 ====================

// UpdateTarget 设一个域名的 SLO 目标（没有就建）
// PUT /api/v2/slo/targets（读目标没有单独的接口：SLO 入口列表里每个域名自带目标）
func (h *SLOHandler) UpdateTarget(w http.ResponseWriter, r *http.Request) {
	var req model.UpdateSLOTargetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求参数无效")
		return
	}

	if field, err := validateTargetRequest(&req); err != nil {
		handler.WriteFieldError(w, field, err.Error())
		return
	}

	// 域名在请求体里、路径上没有：交给审计当对象
	middleware.RecordAuditTarget(r.Context(), "", req.Host)
	middleware.RecordAuditCluster(r.Context(), req.ClusterID)
	if err := h.opsSvc.UpsertSLOTarget(r.Context(), &req); err != nil {
		handler.WriteInternalError(w, "保存 SLO 目标失败", err)
		return
	}

	handler.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ==================== 写入校验 ====================

// SLO 目标的取值范围，与前端目标弹窗（SLOTargetModal）的选项一致
const (
	maxHostLen          = 253 // DNS 名称上限
	maxClusterIDLen     = 128
	maxP95LatencyTarget = 600_000 // 10 分钟（毫秒）
)

// sloWindowOptions 允许的滚动窗口天数（取自 model.SLOWindowOptions）；0 = 用默认值
var sloWindowOptions = func() map[int]bool {
	m := map[int]bool{0: true}
	for _, d := range model.SLOWindowOptions {
		m[d] = true
	}
	return m
}()

// sloHostPattern 域名（可带一层通配前缀 "*."），不含端口与路径
var sloHostPattern = regexp.MustCompile(`^(\*\.)?([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)*[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// validateTargetRequest 校验 SLO 目标写入请求：不合格时给出是哪一项（字段名）与一句说明
func validateTargetRequest(req *model.UpdateSLOTargetRequest) (field string, err error) {
	switch {
	case req.Host == "":
		return "host", errors.New("host required")
	case len(req.Host) > maxHostLen || !sloHostPattern.MatchString(req.Host):
		return "host", errors.New("host 必须是域名")
	case req.ClusterID == "":
		return "clusterId", errors.New("clusterId required")
	case len(req.ClusterID) > maxClusterIDLen:
		return "clusterId", errors.New("clusterId 过长")
	case !sloWindowOptions[req.WindowDays]:
		return "windowDays", fmt.Errorf("windowDays 只能是 %v 之一", model.SLOWindowOptions)
	case req.AvailabilityTarget <= 0 || req.AvailabilityTarget > 100:
		return "availabilityTarget", errors.New("availabilityTarget 必须在 (0, 100] 之间")
	case req.P95LatencyTarget <= 0 || req.P95LatencyTarget > maxP95LatencyTarget:
		return "p95LatencyTarget", fmt.Errorf("p95LatencyTarget 必须在 1–%d 毫秒之间", maxP95LatencyTarget)
	}
	return "", nil
}
