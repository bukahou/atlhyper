package snapshot

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

type fakeEnvironment struct{ version string }

func (f *fakeEnvironment) ReadEnvironment(context.Context) cluster.Environment {
	return cluster.Environment{Version: f.version}
}

type fakeStoredData struct {
	reads int
	err   error
}

func (f *fakeStoredData) LogSources(context.Context, time.Duration) ([]cluster.LogSource, error) {
	return []cluster.LogSource{{Namespace: "shop", Workload: "Deployment/cart", Container: 9}}, f.err
}
func (f *fakeStoredData) IngressScrapes(context.Context, time.Duration) ([]cluster.IngressScrape, error) {
	return []cluster.IngressScrape{{Kind: cluster.IngressTraefik, Reached: 1}}, f.err
}
func (f *fakeStoredData) StoreUsage(context.Context) (*cluster.StoreUsage, error) {
	f.reads++
	if f.err != nil {
		return nil, f.err
	}
	return &cluster.StoreUsage{UsedBytes: 1}, nil
}

// K8s 的每次都看；查库的隔得久一些，中间留着上一次的；库没起来时下一轮就再查
func TestEnvironmentWatcher(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	k8s, data := &fakeEnvironment{version: "v1.32.0"}, &fakeStoredData{err: errors.New("连不上")}
	w := NewEnvironmentWatcher(k8s, data, CollectorSettings{LogNamespaces: []string{"shop"}, Scrapes: &cluster.CollectorScrapes{CiliumDrops: true}}, func() time.Time { return now })
	if w.Latest() != nil {
		t.Error("还没看过")
	}
	w.CheckOnce(context.Background())
	if got := w.Latest(); got.Version != "v1.32.0" || got.Scrapes == nil || !got.Scrapes.CiliumDrops || got.Store != nil || got.ContainerLogs == nil || got.ContainerLogs.Received != nil || got.IngressScrapes != nil {
		t.Errorf("库没起来：%+v", got)
	}
	data.err = nil
	now = now.Add(cluster.EnvironmentEvery)
	w.CheckOnce(context.Background())
	if got := w.Latest(); got.Store == nil || len(got.ContainerLogs.Received) != 1 || len(got.IngressScrapes) != 1 {
		t.Errorf("库起来了：%+v", got)
	}
	k8s.version = "v1.33.0"
	now = now.Add(cluster.EnvironmentEvery)
	w.CheckOnce(context.Background())
	if got := w.Latest(); got.Version != "v1.33.0" || got.Store == nil || len(got.ContainerLogs.Received) != 1 || data.reads != 2 {
		t.Errorf("没到时候不查库、留着上一次的：%+v，查了 %d 次", got, data.reads)
	}
}

// 清单里没有告诉收哪些、没有装遥测：是不知道，不是没有
func TestEnvironmentWatcher_Unknown(t *testing.T) {
	w := NewEnvironmentWatcher(&fakeEnvironment{}, nil, CollectorSettings{}, nil)
	w.CheckOnce(context.Background())
	if got := w.Latest(); got.ContainerLogs != nil || got.Scrapes != nil || got.Store != nil || got.CheckedAt.IsZero() {
		t.Errorf("%+v", got)
	}
}

// 快照带上最近一次看到的；没有接上时不带（主控按旧版处理）
func TestAttachWatched(t *testing.T) {
	w := NewEnvironmentWatcher(&fakeEnvironment{version: "v1.32.0"}, nil, CollectorSettings{}, nil)
	w.CheckOnce(context.Background())
	s := &snapshotService{}
	WithEnvironment(w)(s)
	var with, without cluster.ClusterSnapshot
	s.attachWatched(&with)
	(&snapshotService{}).attachWatched(&without)
	if with.Environment == nil || with.Environment.Version != "v1.32.0" || without.Environment != nil {
		t.Errorf("接上 %+v，没接上 %+v", with.Environment, without.Environment)
	}
}
