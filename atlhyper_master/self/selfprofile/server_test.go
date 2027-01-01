package selfprofile

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandler_OnlyPprof(t *testing.T) {
	h := Handler()
	for path, want := range map[string]int{
		"/debug/pprof/goroutine": http.StatusOK,
		"/debug/pprof/heap":      http.StatusOK,
		"/api/v2/users":          http.StatusNotFound,
		"/":                      http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s：%d，期望 %d", path, rec.Code, want)
		}
	}
}

func TestServer_Disabled(t *testing.T) {
	s := NewSelfProfileServer(0)
	if err := s.Start(); err != nil || s.srv != nil {
		t.Errorf("没配端口时不开：%v", err)
	}
	if err := s.Stop(); err != nil {
		t.Error(err)
	}
}
