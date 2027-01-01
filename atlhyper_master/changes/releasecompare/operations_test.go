package releasecompare

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// steadyOps 每小时固定个数的接口统计：发布（released）之后登录的 P95 从 300 毫秒涨到 1400；服务列表给同样个数
type steadyOps struct {
	released time.Time
	windows  []command.TimeWindow
}

func (s *steadyOps) RunInto(_ context.Context, _, _ string, q command.QueryParams, _ time.Duration, out any) error {
	p := q.(command.QueryTracesParams)
	from, _ := time.Parse(time.RFC3339, p.StartTime)
	to, _ := time.Parse(time.RFC3339, p.EndTime)
	hours := to.Sub(from).Hours()
	p95 := 300.0
	if !from.Before(s.released) {
		p95 = 1400
	}
	var v any = []apm.APMService{{Name: "web", Namespace: "shop", SpanCount: int64(610 * hours), SuccessRate: 1, P95Ms: p95}}
	if p.SubAction == command.TraceListOperations {
		s.windows = append(s.windows, p.TimeWindow)
		v = []apm.OperationStats{
			{ServiceName: "web", Namespace: "shop", OperationName: "POST /login", SpanCount: int64(10 * hours), SuccessRate: 1, P95Ms: p95},
			{ServiceName: "web", Namespace: "shop", OperationName: "GET /", SpanCount: int64(600 * hours), SuccessRate: 1, P95Ms: 12},
			{ServiceName: "web", Namespace: "other", OperationName: "POST /login", SpanCount: 9000, SuccessRate: 1, P95Ms: 5},
		}
	}
	b, _ := json.Marshal(v)
	*(out.(*json.RawMessage)) = b
	return nil
}

func opOf(w OperationsWindow, name string) *apm.OperationStats {
	for i := range w.Operations {
		if w.Operations[i].OperationName == name {
			return &w.Operations[i]
		}
	}
	return nil
}

// 某次发布前后的各接口：默认前后各 30 分钟，与服务级的同一段；同名服务在别的命名空间的不混进来
func TestReleaseAt_Operations(t *testing.T) {
	r2 := now.Add(-2 * time.Hour)
	src := &steadyOps{released: r2}
	c := NewReleaseComparer(Deps{Snapshots: fakeSnap{}, Changes: &fakeChanges{}, APM: src, Now: func() time.Time { return now }})
	got, err := c.ReleaseAt(context.Background(), "c1", "shop", "web", nil, r2.Add(20*time.Second), "", 24*time.Hour)
	if err != nil || got == nil {
		t.Fatalf("%+v %v", got, err)
	}
	if len(got.Before.Operations) != 2 || opOf(got.Before, "POST /login").P95Ms != 300 || opOf(got.After, "POST /login").P95Ms != 1400 || opOf(got.After, "GET /").P95Ms != 12 {
		t.Errorf("前 %+v 后 %+v", got.Before, got.After)
	}
	at, _ := time.Parse(time.RFC3339, got.Release.At)
	if !got.Before.From.Equal(at.Add(-Side)) || !got.After.To.Equal(at.Add(Side)) || got.Release.Compare.Before.From != stamp(at.Add(-Side)) {
		t.Errorf("两边的时间与服务级的不是同一段：%+v %+v %+v", got.Before, got.After, got.Release.Compare.Before)
	}
	if none, err := c.ReleaseAt(context.Background(), "c1", "shop", "web", nil, now.Add(-9*time.Hour), "", 24*time.Hour); err != nil || none != nil {
		t.Errorf("那个时刻没有发布：%+v %v", none, err)
	}
}

// 每小时只有 10 次的接口：30 分钟里只有 5 次，两边放宽到 6 小时，发布后的不越过下一次发布
func TestReleaseAt_WidensForRareOperation(t *testing.T) {
	r2 := now.Add(-2 * time.Hour)
	src := &steadyOps{released: r2}
	c := NewReleaseComparer(Deps{Snapshots: fakeSnap{}, Changes: &fakeChanges{}, APM: src, Now: func() time.Time { return now }})
	got, err := c.ReleaseAt(context.Background(), "c1", "shop", "web", nil, r2, "POST /login", 24*time.Hour)
	if err != nil || got == nil {
		t.Fatalf("%+v %v", got, err)
	}
	if n := opOf(got.Before, "POST /login").SpanCount; n != 60 || len(got.Before.Operations) != 1 {
		t.Errorf("发布前要放宽到 6 小时、只留这个接口：%+v", got.Before)
	}
	if next := now.Add(-10 * time.Minute); !got.After.To.Equal(next) {
		t.Errorf("发布后不越过下一次发布 %v：%v", next, got.After.To)
	}
	src.windows = nil // 请求够多的不放宽
	if _, err := c.ReleaseAt(context.Background(), "c1", "shop", "web", nil, r2, "GET /", 24*time.Hour); err != nil || len(src.windows) != 2 {
		t.Errorf("请求够多时只查两段：%v %v", src.windows, err)
	}
}
