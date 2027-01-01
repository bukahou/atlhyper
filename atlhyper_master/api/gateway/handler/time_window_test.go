package handler

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestWithFromTo(t *testing.T) {
	var got url.Values
	h := WithFromTo(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.Query() })
	for name, c := range map[string]struct {
		query string
		code  int
		start string
	}{
		"没给新参数原样交下去":             {"time_range=1h", http.StatusOK, ""},
		"新参数换成旧参数并作废 time_range": {"from=2026-12-01T09:00:00%2B09:00&to=2026-12-01T10:00:00Z&time_range=7d", http.StatusOK, "2026-12-01T00:00:00Z"},
		"超过 30 天": {"from=2026-10-01T00:00:00Z&to=2026-12-01T00:00:00Z", http.StatusBadRequest, ""},
		"格式不对":    {"from=yesterday", http.StatusBadRequest, ""},
	} {
		got = nil
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, "/x?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
			continue
		}
		if c.code != http.StatusOK {
			continue
		}
		if c.start == "" {
			if got.Get("time_range") != "1h" || got.Get("start_time") != "" {
				t.Errorf("%s：%v", name, got)
			}
		} else if got.Get("start_time") != c.start || got.Get("end_time") != "2026-12-01T10:00:00Z" || got.Get("time_range") != "" || got.Get("from") != "" {
			t.Errorf("%s：%v", name, got)
		}
	}
}
