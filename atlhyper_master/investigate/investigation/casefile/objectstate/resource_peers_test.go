package objectstate

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// limitedIncidents 与真的仓库一样，只给要的那么多起
type limitedIncidents struct {
	casefiletest.MockIncidentRepo
}

func (r *limitedIncidents) List(_ context.Context, opts database.AIOpsIncidentQueryOpts) ([]*database.AIOpsIncident, error) {
	return r.Listed[:min(opts.Limit, len(r.Listed))], nil
}

// 这段时间开的事件多到读不完：写明只看了最近的几起，没看到的不写成「没有事件」；刚好读完的照常写
func TestPeerPods_TooManyIncidents(t *testing.T) {
	round := time.Now().Add(-10 * time.Minute).UTC()
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{cachePod("cache-0", "n1", 0, ""), cachePod("cache-1", "n2", 0, ""), cachePod("cache-2", "n3", 0, "")}}
	render := func(incidents int) string {
		repo := &limitedIncidents{}
		for i := range incidents {
			repo.Listed = append(repo.Listed, &database.AIOpsIncident{ID: fmt.Sprintf("inc-%d", i), Subject: "shop/pod/other", CreatedAt: round})
		}
		repo.Listed[0].Subject = "shop/pod/cache-1"
		repo.Listed[incidents-1].Subject = "shop/pod/cache-2"
		inc := &database.AIOpsIncident{ID: "inc-cur", StartedAt: round}
		return CollectResources(context.Background(), ResourceSources{IncidentRepo: repo, PodSeries: &fakePodSeries{}}, inc, podEntities("cache-0"), nil, snap).RenderPeers(time.UTC)
	}

	all := render(maxPeerIncidents)
	if strings.Count(all, "；有事件 inc-") != 2 || strings.Contains(all, "只看了") {
		t.Errorf("读完了的照常写：\n%s", all)
	}
	got := render(maxPeerIncidents + 1)
	if strings.Count(got, "这段时间开的事件超过 200 起，有没有开事件只看了最近的 200 起") != 1 {
		t.Errorf("要写明没有看完：\n%s", got)
	}
	if !strings.Contains(got, "；有事件 inc-0（") || !strings.Contains(got, "；看过的里面没有它的事件") || strings.Contains(got, "；没有事件") {
		t.Errorf("没看到的不写成没有事件：\n%s", got)
	}
}
