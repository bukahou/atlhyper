package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 500 一律带 code internal；其它状态照旧只给说明
func TestWriteError_InternalHasCode(t *testing.T) {
	for status, wantCode := range map[int]string{http.StatusInternalServerError: "internal", http.StatusBadRequest: ""} {
		rec := httptest.NewRecorder()
		WriteError(rec, status, "x")
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["code"] != wantCode || body["error"] != "x" || rec.Code != status {
			t.Errorf("%d：%v", status, body)
		}
	}
}
