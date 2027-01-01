package casefile

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
)

// brokenReads 接上了、但一律读失败的 Pod 内存曲线与节点历史：写出来的话与「没有接上」不同
type brokenReads struct{}

func (brokenReads) PodSeries(context.Context, string, string, string, string, podmetrics.Window) (*model.PodSeriesView, error) {
	return nil, errors.New("读不到")
}

func (brokenReads) RunInto(context.Context, string, string, command.QueryParams, time.Duration, any) error {
	return errors.New("读不到")
}

// 资源两节要用的三样（事件库、Pod 内存曲线、节点历史）每次组装时从 Sources 里现取：没填的写明没有接上，之后才填的用得上
func TestAssembleIncidentContext_ResourceSourcesReadEachTime(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
	inc.RootCause = "shop/pod/cache-0"
	pods := []cluster.Pod{casefiletest.PodWith("shop", "cache-0", cluster.PodContainerDetail{Name: "cache", State: "running"}),
		casefiletest.PodWith("shop", "cache-1", cluster.PodContainerDetail{Name: "cache", State: "running"})}
	pods[0].Summary.NodeName = "node-1"
	src := &Sources{
		IncidentRepo: &casefiletest.MockIncidentRepo{Incident: inc, Timeline: casefiletest.MakeTestTimeline(),
			Entities: []*database.AIOpsIncidentEntity{{IncidentID: inc.ID, EntityKey: inc.RootCause, Role: "root_cause"}},
			Listed:   []*database.AIOpsIncident{{ID: "inc-peer", RootCause: "shop/pod/cache-1"}, {ID: inc.ID, RootCause: "shop/pod/cache-1"}}},
		Store: &casefiletest.SnapshotStore{Snap: &cluster.ClusterSnapshot{Pods: pods}},
	}
	check := func(step string, wantNodes ...string) {
		ev, err := src.AssembleIncidentContext(context.Background(), inc.ID)
		if err != nil {
			t.Fatal(err)
		}
		pc := ev.PromptContext(0)
		for _, want := range wantNodes {
			if !strings.Contains(pc.NodeResources, want) {
				t.Errorf("%s：节点资源一节缺「%s」：\n%s", step, want, pc.NodeResources)
			}
		}
		if !strings.Contains(pc.PeerPods, "有事件 inc-peer") || strings.Contains(pc.PeerPods, inc.ID) {
			t.Errorf("%s：同类 Pod 一节写它开的事件、不写这一起自己：\n%s", step, pc.PeerPods)
		}
	}
	check("没填", "没有接上节点历史", "没有 Pod 的内存曲线（没有接上）")
	src.PodSeries, src.NodeHistory = brokenReads{}, brokenReads{}
	check("之后才填", "查节点历史失败", "读这个 Pod 的内存曲线失败")
}
