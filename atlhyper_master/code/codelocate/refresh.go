package codelocate

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/code/codelocate/live"
	"AtlHyper/common/logger"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

var log = logger.Module("CodeLocate")

// RefreshInterval 后台多久看一次快照（记版本历史、记下要读的镜像摘要、读一批）
const RefreshInterval = time.Minute

// SnapshotReader 集群快照（datahub.Store 满足）
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// ClusterLister 有哪些集群（datahub.Store 满足）
type ClusterLister interface {
	ListAgents() ([]agentmodel.AgentInfo, error)
}

// Refresher 代码来源的后台任务：只读快照、写自己的两张表（版本历史、镜像标注），⛔ 不放进 Processor
type Refresher struct {
	snaps    SnapshotReader
	clusters ClusterLister
	images   *imagemeta.Cache
	history  *live.History
	now      func() time.Time
}

// NewCodeSourceRefresher 创建；images 为 nil 时不读镜像标注（只记版本历史）
func NewCodeSourceRefresher(snaps SnapshotReader, clusters ClusterLister, images *imagemeta.Cache, history *live.History) *Refresher {
	return &Refresher{snaps: snaps, clusters: clusters, images: images, history: history, now: time.Now}
}

// Run 每 RefreshInterval 一轮，随 ctx 结束
func (r *Refresher) Run(ctx context.Context) {
	ticker := time.NewTicker(RefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		r.RunOnce(ctx)
	}
}

// RunOnce 一轮：各集群的快照记进版本历史；链路里见过的服务的 Pod 的镜像摘要记下要读；读一批；版本历史到时写库
func (r *Refresher) RunOnce(ctx context.Context) {
	agents, err := r.clusters.ListAgents()
	if err != nil {
		log.Warn("列集群失败，这一轮不看", "err", err)
		return
	}
	now := r.now()
	for _, a := range agents {
		snap, err := r.snaps.GetSnapshot(a.ClusterID)
		if err != nil || snap == nil {
			continue
		}
		r.history.Observe(a.ClusterID, snap, now)
		if r.images != nil {
			r.wantImages(snap)
		}
	}
	if r.images != nil {
		r.images.ReadDue(ctx)
	}
	if err := r.history.Flush(ctx, now); err != nil {
		log.Warn("版本历史写库失败，下一轮再写", "err", err)
	}
}

// wantImages 链路里见过的服务的 Pod：认得出应用容器的记它的镜像；认不出的把每个容器的都记下（读到标注后才认得出是哪个）
func (r *Refresher) wantImages(snap *cluster.ClusterSnapshot) {
	hasSource := r.hasSource
	for _, id := range SeenServices(snap) {
		_, pods := live.ServicePods(snap, id.Namespace, id.Name, id.Environment, containersOf(conformanceOf(snap, id)), hasSource)
		for _, p := range pods {
			if p.Digest != "" {
				r.images.Want(p.Repository, p.Digest, p.Platform)
				continue
			}
			for _, c := range podContainers(snap, p.K8sNamespace, p.Pod) {
				_, repo, digest := live.ImageOf(c)
				r.images.Want(repo, digest, p.Platform)
			}
		}
	}
}

func (r *Refresher) hasSource(repository, digest string, p imagemeta.Platform) bool {
	m, ok := r.images.Lookup(digest, p)
	return ok && m.Source != ""
}

// podContainers 快照里一个 Pod 的容器（不含 init）
func podContainers(snap *cluster.ClusterSnapshot, k8sNs, name string) []*cluster.PodContainerDetail {
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Namespace == k8sNs && p.Summary.Name == name {
			out := make([]*cluster.PodContainerDetail, len(p.Containers))
			for j := range p.Containers {
				out[j] = &p.Containers[j]
			}
			return out
		}
	}
	return nil
}
