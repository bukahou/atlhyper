package snapshot

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

type fakeConformanceRepo struct {
	services []apm.ServiceConformance
	err      error
	from, to time.Time
	service  string // 最近一次查的服务名（空 = 全部）
}

func (f *fakeConformanceRepo) CheckConformance(_ context.Context, from, to time.Time, service string) ([]apm.ServiceConformance, error) {
	f.from, f.to, f.service = from, to, service
	if service == "" {
		return f.services, f.err
	}
	var out []apm.ServiceConformance
	for _, s := range f.services {
		if s.Name == service {
			out = append(out, s)
		}
	}
	return out, f.err
}

type stepClock struct{ t time.Time }

func (c *stepClock) now() time.Time { return c.t }

// 自查前只带空的时刻；查完带完整结果；之后只带时刻与摘要；内容变了或满 ConformanceResend 再带完整的；查失败沿用上一次
func TestConformanceChecker_AttachFullOnlyWhenChangedOrResend(t *testing.T) {
	clock := &stepClock{t: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}
	repo := &fakeConformanceRepo{services: []apm.ServiceConformance{{Namespace: "shop", Name: "gateway", ResourceKeys: []string{"service.name"}}}}
	c := NewConformanceChecker(repo, clock.now)

	r := c.attach()
	if r == nil || !r.CheckedAt.IsZero() || r.Full || r.WindowMinutes != 15 {
		t.Fatalf("还没查过：只带空的时刻（Agent 支持体检），%+v", r)
	}

	c.CheckOnce(context.Background())
	if !repo.to.Equal(clock.t) || repo.to.Sub(repo.from) != apm.ConformanceWindow {
		t.Errorf("时间窗 = [%v, %v)", repo.from, repo.to)
	}
	first := c.attach()
	if !first.Full || len(first.Services) != 1 || first.Digest == "" || !first.CheckedAt.Equal(clock.t) {
		t.Fatalf("查完后第一份带完整结果：%+v", first)
	}
	clock.t = clock.t.Add(10 * time.Second)
	if h := c.attach(); h.Full || h.Services != nil || h.Digest != first.Digest || !h.CheckedAt.Equal(first.CheckedAt) {
		t.Errorf("没变：只带时刻与摘要，%+v", h)
	}

	// 下一次自查内容没变：照样只带摘要（时刻更新）
	clock.t = clock.t.Add(time.Minute)
	c.CheckOnce(context.Background())
	if h := c.attach(); h.Full || !h.CheckedAt.Equal(clock.t) {
		t.Errorf("内容没变时不带完整结果，时刻跟着更新：%+v", h)
	}

	// 满 ConformanceResend：照样带一次完整的（主控重启后接得上）
	clock.t = first.CheckedAt.Add(apm.ConformanceResend)
	if r := c.attach(); !r.Full {
		t.Error("满 ConformanceResend 要带完整结果")
	}

	// 内容变了：马上带完整的
	clock.t = clock.t.Add(time.Minute)
	repo.services = append(repo.services, apm.ServiceConformance{Namespace: "shop", Name: "checkout"})
	c.CheckOnce(context.Background())
	if r := c.attach(); !r.Full || len(r.Services) != 2 {
		t.Errorf("内容变了要带完整结果：%+v", r)
	}

	// 查失败：沿用上一次
	repo.err = errors.New("超时")
	clock.t = clock.t.Add(time.Minute)
	c.CheckOnce(context.Background())
	if h := c.attach(); h.Digest == "" || h.CheckedAt.IsZero() {
		t.Errorf("查失败沿用上一次：%+v", h)
	}
}

// 快照组装：体检结果附在副本上，几份快照共用的那一份 OTel 不被改
func TestCollect_ConformanceOnCopy(t *testing.T) {
	clock := &stepClock{t: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}
	c := NewConformanceChecker(&fakeConformanceRepo{}, clock.now)
	shared := &cluster.OTelSnapshot{MetricsNodes: make([]metrics.NodeMetrics, 3)}
	s := &snapshotService{conformance: c}
	s.otelLatest.Store(shared)
	snap := &cluster.ClusterSnapshot{}
	s.attachOTel(snap)
	if snap.OTel == shared || snap.OTel.Conformance == nil || len(snap.OTel.MetricsNodes) != 3 {
		t.Fatalf("要附在副本上：%+v", snap.OTel)
	}
	if shared.Conformance != nil {
		t.Error("共用的那一份被改了")
	}
	// 没有自查（旧版行为）：原样带最近一份
	s2 := &snapshotService{}
	s2.otelLatest.Store(shared)
	snap2 := &cluster.ClusterSnapshot{}
	s2.attachOTel(snap2)
	if snap2.OTel != shared {
		t.Error("没有自查时原样带")
	}
}

// 立刻重查：只查这个服务名；已有结果时换掉其中这个服务名的几份（别的服务原样、整份的查的时刻不变），摘要变了下一份快照带完整结果；
// 交回的是这次现查的时刻与这个服务名的几份
func TestConformanceChecker_RecheckService(t *testing.T) {
	clock := &stepClock{t: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}
	repo := &fakeConformanceRepo{services: []apm.ServiceConformance{
		{Namespace: "shop", Name: "checkout", ResourceKeys: []string{"service.name"}},
		{Namespace: "shop", Name: "gateway", ResourceKeys: []string{"service.name"}},
	}}
	c := NewConformanceChecker(repo, clock.now)

	// 还没查成功过：交回结果，但不并（只有一个服务的整份会让别的服务看起来没被查到）
	early, err := c.RecheckService(context.Background(), "gateway")
	if err != nil || len(early.Services) != 1 || early.Services[0].Name != "gateway" || repo.service != "gateway" {
		t.Fatalf("还没自查过时也能现查：%+v %v", early, err)
	}
	if r := c.attach(); r.Full {
		t.Fatalf("还没自查过：不因现查一个服务就带完整结果，%+v", r)
	}

	c.CheckOnce(context.Background())
	first := c.attach()
	clock.t = clock.t.Add(2 * time.Minute)
	repo.services[1] = apm.ServiceConformance{Namespace: "shop", Name: "gateway", Environment: "dev", ResourceKeys: []string{"deployment.environment.name", "service.name"}}
	got, err := c.RecheckService(context.Background(), "gateway")
	if err != nil {
		t.Fatal(err)
	}
	if !got.CheckedAt.Equal(clock.t) || !got.Full || len(got.Services) != 1 || got.Services[0].Environment != "dev" {
		t.Fatalf("交回这次现查的：%+v", got)
	}
	next := c.attach()
	if !next.Full || next.Digest == first.Digest || !next.CheckedAt.Equal(first.CheckedAt) {
		t.Fatalf("摘要变了：下一份带完整结果，整份的查的时刻不变，%+v", next)
	}
	if len(next.Services) != 2 || next.Services[0].Name != "checkout" || next.Services[1].Environment != "dev" {
		t.Errorf("别的服务原样、这个服务换成现查的：%+v", next.Services)
	}

	// 查失败：不改记下的
	repo.err = errors.New("clickhouse down")
	if _, err := c.RecheckService(context.Background(), "gateway"); err == nil {
		t.Fatal("查失败要报错")
	}
	clock.t = clock.t.Add(time.Second)
	if h := c.attach(); h.Full || h.Digest != next.Digest {
		t.Errorf("查失败时记下的不变：%+v", h)
	}
}
