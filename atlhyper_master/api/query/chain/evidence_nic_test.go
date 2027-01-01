package chain

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

var (
	nicFrom   = time.Date(2026, 12, 11, 6, 0, 0, 0, time.UTC)
	nicWindow = model.ChainWindow{From: nicFrom.Format(time.RFC3339), To: nicFrom.Add(time.Hour).Format(time.RFC3339)}
)

// nicSnapshot 节点 n1（没有压力、上面的 Pod 都正常）与它的网卡；drops 是相对时间轴起点断开的分钟数
func nicSnapshot(carrier *metrics.NetworkCarrier, drops ...int) *cluster.ClusterSnapshot {
	for _, m := range drops {
		at := nicFrom.Add(time.Duration(m) * time.Minute)
		carrier.Recent = append(carrier.Recent, metrics.CarrierDrop{At: at, After: at.Add(-15 * time.Second), Times: 1})
	}
	snap := &cluster.ClusterSnapshot{
		Nodes: []cluster.Node{{Summary: cluster.NodeSummary{Name: "n1"}, Conditions: []cluster.NodeCondition{{Type: "Ready", Status: "True"}}}},
		OTel: &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{{NodeName: "n1", Networks: []metrics.NodeNetwork{
			{Interface: "eno1", Up: true, Carrier: carrier}, {Interface: "wlan0", Carrier: &metrics.NetworkCarrier{WindowSeconds: 86400, From: nicFrom.Add(-time.Hour)}}, {Interface: "lxc1", Up: true}}}}},
	}
	pod := cluster.Pod{Summary: cluster.PodSummary{Name: "web-0", Namespace: "shop", NodeName: "n1"}}
	pod.Status.Phase = "Running"
	snap.Pods = []cluster.Pod{pod}
	return snap
}

func dayCarrier() *metrics.NetworkCarrier {
	return &metrics.NetworkCarrier{WindowSeconds: 86400, From: nicFrom.Add(-time.Hour)}
}

func nicSectionOf(ev *model.LaneEvidence) *model.EvidenceSection {
	for i := range ev.Sections {
		if ev.Sections[i].Title.Code == phrases.CodeEvidenceNIC {
			return &ev.Sections[i]
		}
	}
	return nil
}

// 节点一环：断过写次数与最近一次，且不再按「没有压力、Pod 都正常」排除它
func TestEvidence_NodeNICDropped(t *testing.T) {
	lane := &model.ChainLane{Type: "node", Entity: model.ChainEntity{Kind: "node", Name: "n1"}}
	ev := Evidence(lane, nicSnapshot(dayCarrier(), 5, 20, 90), nicWindow)
	sec := nicSectionOf(ev)
	if sec == nil || len(sec.Items) != 1 || sec.Items[0].Text.Code != phrases.CodeEvidenceNICDropped || sec.Items[0].Tone != model.ToneWarn {
		t.Fatalf("%+v", sec)
	}
	if p := sec.Items[0].Text.Params; p["nic"] != "eno1" || p["count"] != 2 || p["lastAt"] != "2026-12-11T06:20:00Z" || sec.Title.Params["node"] != "n1" {
		t.Errorf("时间轴以外的不算：%v %v", p, sec.Title.Params)
	}
	if ev.Why == nil || ev.Why.Phrase.Code != phrases.CodeWhyNodeNICDropped {
		t.Errorf("断过网卡的节点不能排除：%+v", ev.Why)
	}

	still := dayCarrier()
	since := nicFrom.Add(5 * time.Minute)
	still.DownSince = &since
	if sec := nicSectionOf(Evidence(lane, nicSnapshot(still, 5), nicWindow)); sec.Items[0].Text.Code != phrases.CodeEvidenceNICDown {
		t.Errorf("还没连回来：%+v", sec.Items)
	}
	// 没断过：照旧排除
	quiet := Evidence(lane, nicSnapshot(dayCarrier(), -30), nicWindow)
	if sec := nicSectionOf(quiet); sec.Items[0].Text.Code != phrases.CodeEvidenceNICOK || quiet.Why.Phrase.Code != phrases.CodeWhyNodeRuledOut {
		t.Errorf("没断过：%+v %+v", sec.Items, quiet.Why)
	}
	// 没有数据、数据盖不住这一段：不知道，不说没断过
	late := dayCarrier()
	late.From = nicFrom.Add(30 * time.Minute)
	for name, c := range map[string]*metrics.NetworkCarrier{"没有数据": nil, "半路才有数": late} {
		if sec := nicSectionOf(Evidence(lane, nicSnapshot(c), nicWindow)); sec.Items[0].Text.Code != phrases.CodeEvidenceNICUnknown {
			t.Errorf("%s：%+v", name, sec.Items)
		}
	}
}

// Pod 一环：所在节点的网卡这段时间断过时列出来，没断过不多一节
func TestEvidence_PodNodeNIC(t *testing.T) {
	lane := &model.ChainLane{Type: "pod", Entity: model.ChainEntity{Kind: "pod", Namespace: "shop", Name: "web-0"}}
	if sec := nicSectionOf(Evidence(lane, nicSnapshot(dayCarrier(), 5), nicWindow)); sec == nil || sec.Items[0].Text.Params["nic"] != "eno1" {
		t.Errorf("所在节点断过：%+v", sec)
	}
	for _, c := range []*metrics.NetworkCarrier{dayCarrier(), nil} {
		if sec := nicSectionOf(Evidence(lane, nicSnapshot(c), nicWindow)); sec != nil {
			t.Errorf("没断过、不知道时不列：%+v", sec)
		}
	}
}

// 服务一环：它的 Pod 所在节点的变更（网卡断开、重启）算有关，不进折叠的「无关」
func TestRelatedKeys_ServiceNodes(t *testing.T) {
	snap := nicSnapshot(dayCarrier())
	snap.Deployments = []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop"}}}
	snap.Services = []cluster.Service{{Summary: cluster.ServiceSummary{Name: "web", Namespace: "shop"}, Selector: map[string]string{"app": "web"}}}
	snap.Pods[0].Labels = map[string]string{"app": "web"}
	c := &model.IncidentChain{Window: nicWindow, Lanes: []model.ChainLane{{Type: "service", Entity: model.ChainEntity{Kind: "service", Namespace: "shop", Name: "web"}}}}
	related := RelatedKeys(c, "shop/service/web", snap)
	if !related["_cluster/node/n1"] {
		t.Fatalf("服务的 Pod 所在节点有关：%v", related)
	}
	WithChanges(c, []model.ChangeItem{{At: nicFrom.Add(5 * time.Minute).Format(time.RFC3339), Kind: changes.KindNodeNICDown, Entity: model.ChangeEntity{Key: "_cluster/node/n1", Kind: "node", Name: "n1"}}},
		nil, nicFrom.Add(6*time.Minute), "shop", time.Time{}, related, nil)
	if len(c.Changes) != 1 || len(c.OtherChanges) != 0 {
		t.Errorf("列在有关的变更里：%+v %+v", c.Changes, c.OtherChanges)
	}
}
