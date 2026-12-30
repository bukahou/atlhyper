package log

import "testing"

func TestRequestOf(t *testing.T) {
	type want struct {
		method, path string
		status       int // 0 = 没有
		ms           float64
		failed       bool
	}
	for name, c := range map[string]struct {
		in   map[string]string
		want *want
	}{
		"标准名":           {map[string]string{"http.request.method": "GET", "url.path": "/orders", "http.response.status_code": "200", "http.server.request.duration": "0.031"}, &want{"GET", "/orders", 200, 31, false}},
		"旧的标准名":         {map[string]string{"http.method": "POST", "http.target": "/orders?id=1", "http.status_code": "503"}, &want{"POST", "/orders", 503, -1, true}},
		"常见的写法":         {map[string]string{"method": "put", "path": "/progress", "status": "200", "duration_ms": "58"}, &want{"PUT", "/progress", 200, 58, false}},
		"耗时自己带单位":       {map[string]string{"status": "404", "latency": "1.5s"}, &want{"", "", 404, 1500, false}},
		"没有单位的数说不出多久":   {map[string]string{"method": "GET", "duration": "12"}, &want{"GET", "", 0, -1, false}},
		"status 不是状态码":  {map[string]string{"status": "running", "path": "/data"}, nil},
		"method 是远程调用的": {map[string]string{"method": "ListByStudio", "duration_ms": "22"}, &want{"", "", 0, 22, false}},
		"没有这些字段":        {map[string]string{"user": "alice"}, nil},
		"没有字段":          {nil, nil},
		"耗时是负的":         {map[string]string{"duration_ms": "-1"}, nil},
	} {
		got := RequestOf(c.in)
		if (got == nil) != (c.want == nil) {
			t.Errorf("%s：%+v", name, got)
			continue
		}
		if got == nil {
			continue
		}
		status, ms := 0, -1.0
		if got.Status != nil {
			status = *got.Status
		}
		if got.DurationMs != nil {
			ms = *got.DurationMs
		}
		if g := (want{got.Method, got.Path, status, ms, got.Failed}); g != *c.want {
			t.Errorf("%s：%+v，要 %+v", name, g, *c.want)
		}
	}
}
