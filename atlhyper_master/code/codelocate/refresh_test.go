package codelocate

import (
	"context"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/code/codelocate/live"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

const (
	digA = "sha256:aaaa000000000000000000000000000000000000000000000000000000000000"
	digB = "sha256:bbbb000000000000000000000000000000000000000000000000000000000000"
	digC = "sha256:cccc000000000000000000000000000000000000000000000000000000000000"
)

type fakeSnaps map[string]*cluster.ClusterSnapshot

func (f fakeSnaps) GetSnapshot(id string) (*cluster.ClusterSnapshot, error) { return f[id], nil }
func (f fakeSnaps) ListAgents() ([]agentmodel.AgentInfo, error) {
	var out []agentmodel.AgentInfo
	for id := range f {
		out = append(out, agentmodel.AgentInfo{ClusterID: id})
	}
	return out, nil
}

type countingFetcher struct {
	mu    sync.Mutex
	calls map[string]int
	meta  map[string]imagemeta.Meta
}

func (f *countingFetcher) FetchImageMeta(_ context.Context, repository, digest string, _ imagemeta.Platform) imagemeta.Meta {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[digest]++
	m, ok := f.meta[digest]
	if !ok {
		m = imagemeta.Meta{Status: imagemeta.StatusNoAnnotation}
	}
	m.Digest, m.Repository = digest, repository
	return m
}

type memCodeStore struct {
	mu   sync.Mutex
	meta []database.ImageMeta
	revs []database.WorkloadRevision
}

func (s *memCodeStore) ListImageMeta(context.Context) ([]database.ImageMeta, error) { return nil, nil }
func (s *memCodeStore) UpsertImageMeta(_ context.Context, m database.ImageMeta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.meta = append(s.meta, m)
	return nil
}
func (s *memCodeStore) UpsertWorkloadRevisions(_ context.Context, rows []database.WorkloadRevision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revs = append(s.revs, rows...)
	return nil
}

func ctr(name, image, digest string) cluster.PodContainerDetail {
	return cluster.PodContainerDetail{Name: name, Image: image, SpecImage: image, ImageID: "ghcr.io/example-org/" + name + "@" + digest}
}

// shopSnap 服务 shop/checkout@dev（落在 K8s 命名空间 shop-run，两个容器）；另有一个链路里没有的工作负载 infra/cache
func shopSnap() *cluster.ClusterSnapshot {
	rs := func(ns, name, owner string) cluster.ReplicaSet {
		return cluster.ReplicaSet{CommonMeta: kube.CommonMeta{Name: name, Namespace: ns, OwnerKind: "Deployment", OwnerName: owner}}
	}
	return &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{rs("shop-run", "checkout-1", "checkout"), rs("infra", "cache-1", "cache")},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "shop-run", Name: "checkout-1-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-1"},
				Containers: []cluster.PodContainerDetail{ctr("app", "ghcr.io/example-org/app:dev-1111111", digA), ctr("proxy", "ghcr.io/example-org/proxy:1", digB)}},
			{Summary: cluster.PodSummary{Namespace: "infra", Name: "cache-1-a", OwnerKind: "ReplicaSet", OwnerName: "cache-1"},
				Containers: []cluster.PodContainerDetail{ctr("cache", "example/cache:7", digC)}},
		},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout", Environment: "dev",
			K8sNamespace: "shop-run", WorkloadKind: "Deployment", WorkloadName: "checkout"}}},
	}
}

// 一轮：链路里的服务的镜像记下来读（认不准容器时两个都读）、链路里没有的工作负载不读镜像仓库；全部工作负载都进版本历史；
// 读到标注后下一轮认得出容器，读过的不再读
func TestRefresher_RunOnce(t *testing.T) {
	f := &countingFetcher{calls: map[string]int{}, meta: map[string]imagemeta.Meta{
		digA: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/example-repo", Revision: "1111111"}}}
	store := &memCodeStore{}
	cache := imagemeta.NewImageMetaCache(f, store, imagemeta.DefaultLimits)
	hist := live.NewWorkloadHistory(store)
	snaps := fakeSnaps{"cluster-a": shopSnap()}
	r := NewCodeSourceRefresher(snaps, snaps, cache, hist)
	r.now = func() time.Time { return time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC) }
	r.RunOnce(context.Background())
	if f.calls[digA] != 1 || f.calls[digB] != 1 || f.calls[digC] != 0 {
		t.Errorf("只读链路里服务的镜像（容器认不准时都读）：%v", f.calls)
	}
	if len(store.revs) != 3 {
		t.Errorf("三个容器都进版本历史：%+v", store.revs)
	}
	r.RunOnce(context.Background())
	if f.calls[digA] != 1 || f.calls[digB] != 1 {
		t.Errorf("读过的不再读：%v", f.calls)
	}
	_, pods := live.ServicePods(snaps["cluster-a"], "shop", "checkout", "dev", nil, r.hasSource)
	if len(pods) != 1 || pods[0].Container != "app" || pods[0].ContainerBasis != live.ContainerFromAnnotation {
		t.Errorf("读到标注后认得出应用容器：%+v", pods)
	}
}
