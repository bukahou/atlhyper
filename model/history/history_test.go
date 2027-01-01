package history

import (
	"encoding/json"
	"math"
	"testing"
)

// 几段合起来的平均按份数加权，不是各段平均的平均
func TestBandAdd(t *testing.T) {
	b := Band{Lo: 10, Avg: 20, Hi: 30, N: 60}
	b.Add(Band{Lo: 5, Avg: 80, Hi: 90, N: 20})
	if b.Lo != 5 || b.Hi != 90 || b.N != 80 || math.Abs(b.Avg-35) > 1e-9 {
		t.Errorf("合起来是 %+v，平均要 35", b)
	}
	b.Add(Band{})
	if b.N != 80 || b.Lo != 5 {
		t.Errorf("没有读数的一段不该改动：%+v", b)
	}
	var empty Band
	empty.Add(b)
	if empty != b {
		t.Errorf("空的并进一段要等于那一段：%+v", empty)
	}
}

// 没有读数的项不写进去，读回来还是没有
func TestMachineHourJSON(t *testing.T) {
	raw, err := json.Marshal(MachineHour{Hour: 3600, Node: "node-1", CPU: Band{1, 2.5, 3, 60}})
	if err != nil || string(raw) != `{"t":3600,"node":"node-1","cpu":[1,2.5,3,60]}` {
		t.Fatalf("%s %v", raw, err)
	}
	var back MachineHour
	if err := json.Unmarshal(raw, &back); err != nil || back.CPU != (Band{1, 2.5, 3, 60}) || !back.Memory.IsZero() {
		t.Errorf("%+v %v", back, err)
	}
	if json.Unmarshal([]byte(`{"cpu":[1,2]}`), &back) == nil {
		t.Error("少了几个数的要报错")
	}
}

// 同一个后端的两段：个数相加，桶逐个相加，域名取并集，原来的两份不变
func TestSiteAdd(t *testing.T) {
	a := SiteHour{Backend: "shop/web", Hosts: []string{"a.example.com"}, Requests: 100, Errors: 2, ClientErrors: 1, Latency: &SiteLatency{[]float64{100, 500}, []uint64{90, 9, 1}}}
	b := SiteHour{Backend: "shop/web", Hosts: []string{"b.example.com"}, Requests: 50, Errors: 1, Latency: &SiteLatency{[]float64{100, 500}, []uint64{0, 50, 0}}}
	sum := a
	sum.AddSite(b)
	if sum.Requests != 150 || sum.Errors != 3 || sum.ClientErrors != 1 || len(sum.Hosts) != 2 || sum.Latency.Counts[1] != 59 {
		t.Errorf("%+v %+v", sum, sum.Latency)
	}
	if len(a.Hosts) != 1 || a.Latency.Counts[1] != 9 || b.Latency.Counts[1] != 50 {
		t.Errorf("原来的被改动了：%+v %+v", a, a.Latency)
	}
	if p, ok := sum.Latency.QuantileMs(0.95); !ok || p <= 100 || p > 500 {
		t.Errorf("P95 = %v %v", p, ok)
	}
	if _, ok := (*SiteLatency)(nil).QuantileMs(0.95); ok {
		t.Error("没有分布时不能给 0")
	}
}
