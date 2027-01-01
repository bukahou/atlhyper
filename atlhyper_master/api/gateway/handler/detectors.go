package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/detect/detectorswitch"
	"AtlHyper/atlhyper_master/shared/model"
)

// 请求体只有一个布尔值
const maxDetectorBody = 1 << 10

// DetectorsHandler 通知 · 告警条件页的「系统自带的」检测与开关
type DetectorsHandler struct {
	svc detectorswitch.Switches // nil = 没有接上（返回 404）
}

// NewDetectorsHandler 创建自带检测 Handler
func NewDetectorsHandler(svc detectorswitch.Switches) *DetectorsHandler {
	return &DetectorsHandler{svc: svc}
}

// List GET /api/v2/notify/detectors
func (h *DetectorsHandler) List(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "自带检测没有接上")
		return
	}
	WriteJSON(w, http.StatusOK, h.svc.List())
}

// Update PUT /api/v2/notify/detectors/{key} {"enabled": false}
func (h *DetectorsHandler) Update(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "自带检测没有接上")
		return
	}
	var body model.DetectorUpdate
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDetectorBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.Enabled == nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "请求体要有 enabled")
		return
	}
	d, err := h.svc.Set(r.Context(), model.DetectorKey(r.PathValue("key")), *body.Enabled)
	switch {
	case errors.Is(err, detectorswitch.ErrUnknownDetector):
		WriteViewError(w, http.StatusNotFound, CodeNotFound, err.Error())
	case err != nil:
		WriteError(w, http.StatusInternalServerError, "保存开关失败")
	default:
		WriteJSON(w, http.StatusOK, d)
	}
}
