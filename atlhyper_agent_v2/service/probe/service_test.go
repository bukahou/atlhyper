package probe

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"AtlHyper/model_v3/probe"
)

func TestComposeTargets(t *testing.T) {
	hosts := map[string][]string{
		"shop.example.com":   {"shop/web"},
		"API.example.com":    {"shop/api"},
		"*.example.com":      {"shop/web"},
		"10.0.0.1":           nil,
		"bad_host.example":   nil,
		"static.example.com": nil, // 没有后端也打
	}
	configured := []probe.Target{
		{Host: "api.example.com", Path: "/healthz", Expect: probe.Expect2xx3xx, IntervalSeconds: 60, FailAfter: 5},
		{Host: "evil.example.net", Path: "/", Expect: probe.Expect2xx, IntervalSeconds: 30, FailAfter: 3},      // 路由里没有：不打
		{Host: "shop.example.com", Path: "//evil", Expect: probe.Expect2xx, IntervalSeconds: 30, FailAfter: 3}, // 不合格：用默认
	}
	got := composeTargets(hosts, configured)
	if len(got) != 3 {
		t.Fatalf("三个合法域名：%+v", got)
	}
	if got[0].Host != "api.example.com" || got[0].Path != "/healthz" || got[0].IntervalSeconds != 60 {
		t.Errorf("配置过的用配置（域名小写）：%+v", got[0])
	}
	if got[1].Host != "shop.example.com" || got[1].Path != "/" {
		t.Errorf("配置不合格的用默认：%+v", got[1])
	}
	if got[2].Host != "static.example.com" {
		t.Errorf("没有后端的域名也打：%+v", got[2])
	}
}

func TestValidHost(t *testing.T) {
	for h, want := range map[string]bool{
		"shop.example.com": true, "a-b.example.com": true, "example": false, "*.example.com": false,
		"10.0.0.1": false, "shop.example.com:443": false, "-a.example.com": false, "a..example.com": false, "": false,
	} {
		if validHost(h) != want {
			t.Errorf("%q：期望 %v", h, want)
		}
	}
}

type fakeHosts struct {
	hosts map[string][]string
	err   error
}

func (f *fakeHosts) GetHostBackends(context.Context) (map[string][]string, error) {
	return f.hosts, f.err
}

type fakeConfig struct {
	targets []probe.Target
	err     error
}

func (f *fakeConfig) GetProbeTargets(context.Context) ([]probe.Target, error) {
	return f.targets, f.err
}

type fakeProber struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeProber) Probe(_ context.Context, host, path string) Result {
	f.mu.Lock()
	f.calls = append(f.calls, host+path)
	f.mu.Unlock()
	return Result{Host: host, Path: path, StatusCode: 200}
}

type fakeEmitter struct {
	rounds [][]Result
	err    error
}

func (f *fakeEmitter) Emit(_ context.Context, rs []Result) error {
	f.rounds = append(f.rounds, rs)
	return f.err
}
func (f *fakeEmitter) Shutdown(context.Context) error { return nil }

func TestProbeService(t *testing.T) {
	hosts := &fakeHosts{hosts: map[string][]string{"a.example.com": nil, "b.example.com": nil}}
	cfg := &fakeConfig{targets: []probe.Target{{Host: "b.example.com", Path: "/x", Expect: probe.Expect2xx, IntervalSeconds: 60, FailAfter: 3}}}
	pr, em := &fakeProber{}, &fakeEmitter{}
	s := NewProbeService(hosts, cfg, pr, em).(*probeService)
	ctx := context.Background()
	s.RefreshTargets(ctx)

	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s.ProbeDue(ctx, t0)
	if len(em.rounds) != 1 || len(em.rounds[0]) != 2 {
		t.Fatalf("第一轮两个都打：%+v", em.rounds)
	}
	s.ProbeDue(ctx, t0.Add(30*time.Second))
	if len(em.rounds) != 2 || len(em.rounds[1]) != 1 || em.rounds[1][0].Host != "a.example.com" {
		t.Fatalf("30 秒后只打默认间隔的那个：%+v", em.rounds)
	}
	s.ProbeDue(ctx, t0.Add(45*time.Second))
	if len(em.rounds) != 2 {
		t.Fatal("都没到时间时不发")
	}

	// 拉配置失败：沿用上一次的配置
	cfg.err = errors.New("master down")
	s.RefreshTargets(ctx)
	if s.targets[1].Path != "/x" {
		t.Errorf("沿用上一次的配置：%+v", s.targets)
	}
	// 路由里没了的域名不再打
	hosts.hosts = map[string][]string{"a.example.com": nil}
	s.RefreshTargets(ctx)
	if len(s.targets) != 1 || len(s.next) != 1 {
		t.Errorf("路由里没了就不打：%+v %+v", s.targets, s.next)
	}
}
