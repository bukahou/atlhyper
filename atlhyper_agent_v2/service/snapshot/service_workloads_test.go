package snapshot

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

type fakeServiceWorkloads struct {
	rows  []apm.ServiceWorkload
	err   error
	calls int
	since time.Duration
}

func (f *fakeServiceWorkloads) ListServiceWorkloads(_ context.Context, since time.Duration) ([]apm.ServiceWorkload, error) {
	f.calls++
	f.since = since
	return f.rows, f.err
}

// 记下链路服务名 → Deployment：启动时查一次最近 7 天，之后每轮合进最近 15 分钟的服务列表（新的为准），7 天没见过的忘掉
func TestServiceWorkloadMemory(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	repo := &fakeServiceWorkloads{rows: []apm.ServiceWorkload{
		{Namespace: "shop", Service: "gateway-dev", Workload: "gateway", LastSeen: t0.Add(-48 * time.Hour)},
		{Namespace: "shop", Service: "old-dev", Workload: "old", LastSeen: t0.Add(-6 * 24 * time.Hour)},
	}}
	m := newServiceWorkloadMemory(repo)
	ctx := context.Background()

	got := m.observe(ctx, t0, []apm.APMService{{Namespace: "shop", Name: "user-dev", Workload: "user"}, {Namespace: "shop", Name: "bare"}})
	if repo.calls != 1 || repo.since != serviceWorkloadKeep {
		t.Fatalf("第一次查最近 7 天：%d 次，%s", repo.calls, repo.since)
	}
	if len(got) != 3 || got[0].Service != "gateway-dev" || got[1].Service != "old-dev" || got[2].Service != "user-dev" || !got[2].LastSeen.Equal(t0) {
		t.Fatalf("7 天的加上这一轮标了 Deployment 的，按命名空间、服务名排：%+v", got)
	}

	// 之后不再查；这一轮的标注改了以它为准
	got = m.observe(ctx, t0.Add(time.Minute), []apm.APMService{{Namespace: "shop", Name: "gateway-dev", Workload: "gateway-v2"}})
	if repo.calls != 1 {
		t.Errorf("查成功后不再查：%d 次", repo.calls)
	}
	if got[0].Workload != "gateway-v2" {
		t.Errorf("新见到的为准：%+v", got[0])
	}

	// 7 天没再见过的忘掉
	got = m.observe(ctx, t0.Add(25*time.Hour), nil)
	for _, w := range got {
		if w.Service == "old-dev" {
			t.Errorf("超过 7 天没见过的应当忘掉：%+v", got)
		}
	}
}

// 查 7 天失败：照样记这一轮的；隔一段时间再试，不每轮都查
func TestServiceWorkloadMemory_SeedRetry(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	repo := &fakeServiceWorkloads{err: errors.New("boom")}
	m := newServiceWorkloadMemory(repo)
	ctx := context.Background()
	got := m.observe(ctx, t0, []apm.APMService{{Namespace: "shop", Name: "user-dev", Workload: "user"}})
	if len(got) != 1 {
		t.Errorf("失败时照样记这一轮的：%+v", got)
	}
	m.observe(ctx, t0.Add(time.Minute), nil)
	if repo.calls != 1 {
		t.Errorf("重试间隔内不再查：%d 次", repo.calls)
	}
	repo.err = nil
	m.observe(ctx, t0.Add(serviceWorkloadRetry), nil)
	if repo.calls != 2 {
		t.Errorf("过了重试间隔再查：%d 次", repo.calls)
	}
	if got := newServiceWorkloadMemory(nil).observe(ctx, t0, []apm.APMService{{Namespace: "a", Name: "b", Workload: "c"}}); len(got) != 1 {
		t.Errorf("没有仓库（没配 ClickHouse 不会走到这里）也能用：%+v", got)
	}
}

// 同名服务在两个环境：各记一条，带各自的 K8s 命名空间（不互相覆盖）；没报环境的与以前一样一条
func TestServiceWorkloadMemory_ByEnvironment(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	m := newServiceWorkloadMemory(nil)
	got := m.observe(context.Background(), t0, []apm.APMService{
		{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev", Workload: "checkout"},
		{Namespace: "shop", Name: "checkout", Environment: "prod", K8sNamespace: "shop-prod", Workload: "checkout"},
		{Namespace: "shop", Name: "cart", Workload: "cart"},
	})
	if len(got) != 3 {
		t.Fatalf("两个环境各一条：%+v", got)
	}
	if got[1].Environment != "dev" || got[1].K8sNamespace != "shop-dev" || got[2].Environment != "prod" || got[2].K8sNamespace != "shop-prod" {
		t.Errorf("各带自己的落点：%+v", got)
	}
	if got[0].Service != "cart" || got[0].Environment != "" || got[0].K8sNamespace != "" {
		t.Errorf("没报环境的与以前一样：%+v", got[0])
	}
}
