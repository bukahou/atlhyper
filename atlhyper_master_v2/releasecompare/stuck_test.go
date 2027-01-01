package releasecompare

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// twoClusters 两个集群各有一次 20 分钟前的发布等着看；stuck 那个的查询一直不回
type twoClusters struct {
	mu    sync.Mutex
	saved map[string]string
	asked map[string]int
}

func (t *twoClusters) ListAgents() ([]agentmodel.AgentInfo, error) {
	return []agentmodel.AgentInfo{{ClusterID: "stuck", Status: agentmodel.StatusOnline}, {ClusterID: "fine", Status: agentmodel.StatusOnline}}, nil
}
func (t *twoClusters) GetSnapshot(string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{FetchedAt: now, Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop"}}},
		OTel: &cluster.OTelSnapshot{APMServicesAt: now, APMServices: []apm.APMService{{Name: "web", Namespace: "shop", Workload: "web", SpanCount: 100, SuccessRate: 1}}}}, nil
}
func (t *twoClusters) List(_ context.Context, q database.ChangeEventQuery) ([]database.ChangeEvent, error) {
	return []database.ChangeEvent{{ID: q.ClusterID, At: now.Add(-20 * time.Minute), Kind: "rollout", EntityKey: "shop/deployment/web", ReleaseCheck: model.ReleaseCheckPending,
		Detail: `{"usualAtRelease":{"web":[{"metric":"errorPct","high":3},{"metric":"p99Ms","high":400}]}}`}}, nil
}
func (t *twoClusters) SetReleaseCheck(_ context.Context, ids []string, check string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.saved[ids[0]] = check
	return nil
}
func (t *twoClusters) RunInto(ctx context.Context, clusterID, _ string, _ command.QueryParams, _ time.Duration, out any) error {
	t.mu.Lock()
	t.asked[clusterID]++
	t.mu.Unlock()
	if clusterID == "stuck" {
		<-ctx.Done()
		return ctx.Err()
	}
	*(out.(*json.RawMessage)), _ = json.Marshal([]apm.APMService{svc99(200, 1, 60, 100)})
	return nil
}

// 一个集群的查询卡住：别的集群照看；卡住的那个到时限就放手，隔一会儿再试
func TestCheckReleases_OneClusterStuck(t *testing.T) {
	t.Parallel()
	src := &twoClusters{saved: map[string]string{}, asked: map[string]int{}}
	w := NewReleaseWatcher(WatchDeps{Releases: src, Clusters: src, APM: src, Now: func() time.Time { return now }})
	w.round = 100 * time.Millisecond
	began := time.Now()
	w.CheckReleases(context.Background())
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("卡了 %s", took)
	}
	if src.saved["fine"] == "" || src.saved["stuck"] != "" {
		t.Errorf("%v", src.saved)
	}
	w.CheckReleases(context.Background())
	if src.asked["stuck"] != 1 {
		t.Errorf("刚失败过，这一轮不再试：查了 %d 次", src.asked["stuck"])
	}
}
