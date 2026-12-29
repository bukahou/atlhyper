package apm

import "testing"

func TestPartlySent(t *testing.T) {
	for _, c := range []struct {
		m       *MeteredRequests
		percent float64
		partly  bool
	}{
		{nil, 0, false}, // 旧版 Station、没报请求指标
		{&MeteredRequests{Requests: 1000, Spans: 104}, 10.4, true},
		{&MeteredRequests{Requests: 1000, Spans: 930}, 93, false}, // 两边的时间对不齐
		{&MeteredRequests{Requests: 99, Spans: 3}, 0, false},      // 太少，说不出
		{&MeteredRequests{Requests: 500, Spans: 540}, 108, false}, // 段还多一点：时间窗的两头
	} {
		if p, ok := c.m.PartlySent(); p != c.percent || ok != c.partly {
			t.Errorf("%+v：%v%%、只送了一部分 = %v", c.m, p, ok)
		}
	}
}
