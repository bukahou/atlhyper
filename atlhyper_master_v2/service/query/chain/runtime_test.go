package chain

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

type fakeRuntime struct {
	data  *apm.RuntimeData
	asked int
}

func (f *fakeRuntime) ServiceRuntime(context.Context, string, string, string, time.Time, time.Time) (*apm.RuntimeData, error) {
	f.asked++
	return f.data, nil
}

// 有运行时异常信号的服务，在它下面加一行「运行时」：画最早出问题的那一项，起点取信号的首次时间；没有信号的服务不加
func TestWithRuntime(t *testing.T) {
	svc, other := member("shop", "service", "checkout"), member("shop", "service", "web")
	detail := detailOf(svc.EntityKey, svc, other)
	now := t0.Add(time.Hour)
	signals := []aiops.MemberSignal{
		{EntityKey: svc.EntityKey, Metric: "runtime_heap_bytes", FirstSeen: t0.Add(3 * time.Minute)},
		{EntityKey: svc.EntityKey, Metric: "db_pool_saturated", FirstSeen: t0.Add(5 * time.Minute)},
	}
	c := Build(context.Background(), detail, signals, snapWithSeries(), nil, now)
	rt := &fakeRuntime{data: &apm.RuntimeData{Series: []apm.RuntimeSeries{
		{Metric: apm.RuntimeHeapBytes, Points: []apm.RuntimeValue{{At: t0, Value: 1e8}, {At: t0.Add(3 * time.Minute), Value: 4e8}}},
	}}}
	WithRuntime(context.Background(), c, detail, signals, rt, now)

	var idx = -1
	for i, l := range c.Lanes {
		if l.Type == "runtime" {
			idx = i
		}
	}
	if idx < 1 || c.Lanes[idx-1].Entity.Name != "checkout" || countType(c, "runtime") != 1 || rt.asked != 1 {
		t.Fatalf("运行时一行紧跟在它的服务下面、只有一行：%+v", c.Lanes)
	}
	l := c.Lanes[idx]
	if l.Metric == nil || l.Metric.Key != apm.RuntimeHeapBytes || l.Metric.Unit != "bytes" || l.OnsetIndex == nil || c.Timestamps[*l.OnsetIndex] != "2026-11-30T05:03:00Z" {
		t.Errorf("画最早出问题的一项（堆）、起点取信号首次：%+v", l)
	}
	if l.Current == nil || l.Current.Value != 4e8 || l.Entity.Kind != "runtime" || l.Entity.Namespace != "shop" {
		t.Errorf("现在的值与实体：%+v", l)
	}

	light := Build(context.Background(), detail, signals, snapWithSeries(), nil, now)
	WithRuntime(context.Background(), light, detail, signals, nil, now)
	if countType(light, "runtime") != 1 {
		t.Errorf("不取曲线（取证据时）也排出这一行")
	}
	_ = model.ChainRoleRoot
}
