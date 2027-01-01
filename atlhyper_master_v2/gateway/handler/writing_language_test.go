package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/ai/writinglang"
)

type memSettingRows struct{ rows map[string]*database.Setting }

func (m *memSettingRows) Get(_ context.Context, key string) (*database.Setting, error) {
	return m.rows[key], nil
}
func (m *memSettingRows) Set(_ context.Context, s *database.Setting) error {
	m.rows[s.Key] = s
	return nil
}

// 读与改的响应合规格；不在可选项里、多了字段、不是 JSON 回 400；没接上回 404
func TestWritingLanguage_Responses(t *testing.T) {
	h := NewWritingLanguageHandler(writinglang.NewWritingLanguageSettings(&memSettingRows{rows: map[string]*database.Setting{}}))
	rec := httptest.NewRecorder()
	h.Get(rec, httptest.NewRequest(http.MethodGet, "/api/v2/ai/writing-language", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"language":"zh"`) {
		t.Fatalf("读：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/ai/writing-language", http.StatusOK, rec.Body.Bytes())

	rec = httptest.NewRecorder()
	h.Put(rec, httptest.NewRequest(http.MethodPut, "/api/v2/ai/writing-language", strings.NewReader(`{"language":"ja"}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"language":"ja"`) {
		t.Fatalf("改：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPut, "/api/v2/ai/writing-language", http.StatusOK, rec.Body.Bytes())

	for name, body := range map[string]string{"不在可选项里": `{"language":"fr"}`, "多了字段": `{"language":"ja","x":1}`, "不是 JSON": `ja`} {
		rec := httptest.NewRecorder()
		h.Put(rec, httptest.NewRequest(http.MethodPut, "/api/v2/ai/writing-language", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s：期望 400，实际 %d", name, rec.Code)
		}
		contract.AssertResponse(t, http.MethodPut, "/api/v2/ai/writing-language", http.StatusBadRequest, rec.Body.Bytes())
	}
	rec = httptest.NewRecorder()
	NewWritingLanguageHandler(nil).Get(rec, httptest.NewRequest(http.MethodGet, "/api/v2/ai/writing-language", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("没接上：%d", rec.Code)
	}
}
