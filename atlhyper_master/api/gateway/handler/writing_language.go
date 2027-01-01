package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
)

// 请求体只有一个语言代码
const maxWritingLanguageBody = 1 << 10

// WritingLanguageSettings 后台调查与复盘的写作语言（writinglang.Settings 满足）
type WritingLanguageSettings interface {
	View(ctx context.Context) (*model.AIWritingLanguage, error)
	Set(ctx context.Context, lang string, by int64) (*model.AIWritingLanguage, error)
}

// WritingLanguageHandler 设置 · AI 的「AI 用什么语言写」
type WritingLanguageHandler struct {
	svc WritingLanguageSettings // nil = 没有接上（返回 404）
}

// NewWritingLanguageHandler 创建写作语言 Handler
func NewWritingLanguageHandler(svc WritingLanguageSettings) *WritingLanguageHandler {
	return &WritingLanguageHandler{svc: svc}
}

// Get GET /api/v2/ai/writing-language
func (h *WritingLanguageHandler) Get(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "写作语言没有接上")
		return
	}
	v, err := h.svc.View(r.Context())
	if err != nil {
		WriteInternalError(w, "读取写作语言失败", err)
		return
	}
	WriteJSON(w, http.StatusOK, v)
}

// Put PUT /api/v2/ai/writing-language {"language":"ja"}（改的人取自登录主体）
func (h *WritingLanguageHandler) Put(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "写作语言没有接上")
		return
	}
	var body model.AIWritingLanguageUpdate
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWritingLanguageBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "请求体不合格")
		return
	}
	by, _ := middleware.GetUserID(r.Context())
	v, err := h.svc.Set(r.Context(), body.Language, by)
	switch {
	case errors.Is(err, model.ErrWritingLanguageInvalid):
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
	case err != nil:
		WriteInternalError(w, "保存写作语言失败", err)
	default:
		WriteJSON(w, http.StatusOK, v)
	}
}
