package chain

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

func evidenceSnap() *cluster.ClusterSnapshot {
	pod := func(name, node, phase string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: "data", NodeName: node}, Status: cluster.PodStatus{Phase: phase}}
	}
	db := pod("inventory-db-0", "worker-1", "Running")
	db.Containers = []cluster.PodContainerDetail{{Name: "postgres", Limits: map[string]string{"memory": "512Mi"}, RestartCount: 6, LastTerminationReason: "OOMKilled",
		LastTerminationTime: t0.Add(5 * time.Minute).Format(time.RFC3339)}}
	ref := func(name string) kube.ResourceRef {
		return kube.ResourceRef{Kind: "Pod", Namespace: "data", Name: name}
	}
	return &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{db, pod("web-1", "worker-1", "Running"), pod("cron-1", "worker-2", "Failed")},
		Nodes: []cluster.Node{
			{Summary: cluster.NodeSummary{Name: "worker-1"}, Conditions: []cluster.NodeCondition{{Type: "Ready", Status: "True"}, {Type: "MemoryPressure", Status: "False"}, {Type: "NetworkUnavailable", Status: "False"}}},
			{Summary: cluster.NodeSummary{Name: "worker-2"}, Conditions: []cluster.NodeCondition{{Type: "Ready", Status: "True"}, {Type: "DiskPressure", Status: "True"}}},
		},
		Events: []cluster.Event{
			{Type: "Warning", Reason: "OOMKilling", Count: 6, InvolvedObject: ref("inventory-db-0"), LastTimestamp: t0.Add(5 * time.Minute)},
			{Type: "Normal", Reason: "Pulled", Count: 1, InvolvedObject: ref("inventory-db-0"), LastTimestamp: t0},
			{Type: "Warning", Reason: "BackOff", Count: 3, InvolvedObject: ref("web-1"), LastTimestamp: t0},
		},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", RPS: 0, SuccessRate: 0, P95Ms: 120}}},
	}
}

// evidenceWindow 故障链的时间轴：t0 前后各 30 分钟
var evidenceWindow = model.ChainWindow{From: t0.Add(-30 * time.Minute).Format(time.RFC3339), To: t0.Add(30 * time.Minute).Format(time.RFC3339)}

func laneOf(typ, ns, name, role string) *model.ChainLane {
	return &model.ChainLane{Key: "lane-x", Type: typ, Entity: model.ChainEntity{Key: ns + "/" + typ + "/" + name, Kind: typ, Namespace: ns, Name: name}, Role: role}
}

func TestEvidence_Pod(t *testing.T) {
	l := laneOf("pod", "data", "inventory-db-0", model.ChainRoleRoot)
	l.Marks = []model.ChainMark{{Index: 3, Kind: "oom_killed"}, {Index: 5, Kind: "oom_killed"}}
	e := Evidence(l, evidenceSnap(), evidenceWindow)
	if len(e.Sections) != 2 || e.Sections[0].Kind != model.EvidenceKindList || e.Sections[1].Kind != model.EvidenceKindKV {
		t.Fatalf("节：%+v", e.Sections)
	}
	ev := e.Sections[0].Items
	if len(ev) != 2 || ev[0].Text.Params["reason"] != "OOMKilling" || ev[0].Tone != model.ToneCrit || ev[1].Tone != model.ToneOK || ev[0].Sub == nil {
		t.Errorf("只取这个 Pod 的事件、最近的在前、Warning 标红：%+v", ev)
	}
	rows := e.Sections[1].Rows
	if len(rows) != 4 || rows[0].Text != "512Mi" || rows[1].Text != "—" || *rows[2].Value != 6 || rows[2].Tone != model.ToneWarn || rows[3].Text != "OOMKilled" || rows[3].Tone != model.ToneCrit {
		t.Errorf("容器：%+v", rows)
	}
	if e.Why == nil || e.Why.Phrase.Code != phrases.CodeWhyRootKilled || e.Why.Phrase.Params["count"] != 2 || e.Why.Source != "rules" {
		t.Errorf("源头被终止：%+v", e.Why)
	}
}

func TestEvidence_Node(t *testing.T) {
	ok := Evidence(laneOf("node", "", "worker-1", model.ChainRoleContext), evidenceSnap(), evidenceWindow)
	if len(ok.Sections) != 3 || len(ok.Sections[0].Rows) != 2 {
		t.Fatalf("状况（只列 Ready 与压力类）、上面的 Pod、网卡三节：%+v", ok.Sections)
	}
	if items := ok.Sections[1].Items; len(items) != 1 || items[0].Text.Params["ok"] != 2 || items[0].Text.Params["total"] != 2 {
		t.Errorf("节点上的 Pod：%+v", items)
	}
	if ok.Why == nil || ok.Why.Phrase.Code != phrases.CodeWhyNodeRuledOut || ok.Why.Tone != model.ToneOK {
		t.Errorf("没有压力、Pod 都正常 → 排除：%+v", ok.Why)
	}
	bad := Evidence(laneOf("node", "", "worker-2", model.ChainRoleContext), evidenceSnap(), evidenceWindow)
	if bad.Sections[0].Rows[1].Tone != model.ToneCrit || len(bad.Sections[1].Items) != 2 || bad.Sections[1].Items[0].Text.Params["status"] != "Failed" {
		t.Errorf("有压力、有 Pod 失败：%+v", bad.Sections)
	}
	if bad.Why == nil || bad.Why.Phrase.Code != phrases.CodeWhyNoSignal {
		t.Errorf("不能排除，也没有信号：%+v", bad.Why)
	}
}

// 节点上正在被删除的 Pod：列出来写「正在被删除」（提示色），不算正常运行，节点也就不按「Pod 都正常」排除
func TestEvidence_NodePodBeingDeleted(t *testing.T) {
	snap := evidenceSnap()
	deadline := t0.Add(10 * time.Minute)
	snap.Pods[1].Summary.DeletionTimestamp = &deadline // worker-1 上的 web-1，阶段仍是 Running
	e := Evidence(laneOf("node", "", "worker-1", model.ChainRoleContext), snap, evidenceWindow)
	items := e.Sections[1].Items
	if len(items) != 2 || items[0].Text.Code != phrases.CodeEvidencePodBeingDeleted || items[0].Text.Params["name"] != "web-1" || items[0].Tone != model.ToneWarn {
		t.Fatalf("正在被删除的 Pod：%+v", items)
	}
	if last := items[1].Text.Params; last["ok"] != 1 || last["total"] != 2 {
		t.Errorf("正常运行的只数没在删除的：%+v", last)
	}
	if e.Why != nil && e.Why.Phrase.Code == phrases.CodeWhyNodeRuledOut {
		t.Errorf("有 Pod 正在被删除时不说「Pod 都正常」：%+v", e.Why)
	}
}

func TestEvidence_ServiceAndPropagated(t *testing.T) {
	l := laneOf("service", "shop", "checkout", model.ChainRolePropagated)
	d, i := 90, 9
	l.DelayFromRootSeconds, l.OnsetIndex = &d, &i
	e := Evidence(l, evidenceSnap(), evidenceWindow)
	if len(e.Sections) != 1 || len(e.Sections[0].Rows) != 3 || e.Sections[0].Rows[1].Value != nil || e.Sections[0].Rows[1].Text != "—" || *e.Sections[0].Rows[2].Value != 120 {
		t.Errorf("服务现在的数（没请求时不算错误率）：%+v", e.Sections)
	}
	if e.Why == nil || e.Why.Phrase.Code != phrases.CodeWhyPropagated || e.Why.Phrase.Params["delaySeconds"] != 90 {
		t.Errorf("比源头晚：%+v", e.Why)
	}
	if e := Evidence(laneOf("pod", "data", "gone", model.ChainRoleRoot), nil, evidenceWindow); len(e.Sections) != 0 || e.Why == nil || e.Why.Phrase.Code != phrases.CodeWhyRootFirst {
		t.Errorf("没有快照只有判断：%+v", e)
	}
}

// 上一次被终止的原因：结束时刻在这次的时间轴里才标红；早于这段的写明时刻、不标红（不是这次的原因）；时刻不知道的只提醒
func TestEvidence_PodLastTerminationOutsideWindow(t *testing.T) {
	snap := evidenceSnap()
	c := &snap.Pods[0].Containers[0]
	lastRow := func() model.EvidenceRow {
		t.Helper()
		e := Evidence(laneOf("pod", "data", "inventory-db-0", model.ChainRoleRoot), snap, evidenceWindow)
		rows := e.Sections[1].Rows
		return rows[len(rows)-1]
	}
	stale := t0.Add(-3*time.Hour - 34*time.Minute).Format(time.RFC3339)
	c.LastTerminationTime = stale
	if r := lastRow(); r.Label.Code != phrases.CodeKVLastTerminationEarlier || r.Label.Params["at"] != stale || r.Text != "OOMKilled" || r.Tone != model.ToneOK {
		t.Errorf("早于时间轴：%+v", r)
	}
	c.LastTerminationTime = ""
	if r := lastRow(); r.Label.Code != phrases.CodeKVLastTermination || r.Tone != model.ToneWarn {
		t.Errorf("时刻不知道：%+v", r)
	}
	// 阳性对照：时间轴里的照旧标红
	c.LastTerminationTime = t0.Format(time.RFC3339)
	if r := lastRow(); r.Label.Code != phrases.CodeKVLastTermination || r.Tone != model.ToneCrit {
		t.Errorf("时间轴里：%+v", r)
	}
}

// 正在被删除的 Pod：一环的证据先写明正在被删除（发起删除的时刻、宽限多久、什么时候到期），其余几节照旧
func TestEvidence_PodBeingDeleted(t *testing.T) {
	snap := evidenceSnap()
	deadline := t0.Add(10 * time.Minute)
	grace := int64(600)
	snap.Pods[0].Summary.DeletionTimestamp, snap.Pods[0].Summary.DeletionGracePeriodSeconds = &deadline, &grace
	e := Evidence(laneOf("pod", "data", "inventory-db-0", model.ChainRoleRoot), snap, evidenceWindow)
	if len(e.Sections) != 3 || e.Sections[0].Title.Code != phrases.CodeEvidencePodDeletion || e.Sections[1].Title.Code != phrases.CodeEvidenceK8sEvents {
		t.Fatalf("节：%+v", e.Sections)
	}
	items := e.Sections[0].Items
	if len(items) != 1 || items[0].Tone != model.ToneWarn || items[0].Text.Code != phrases.CodeEvidencePodTerminating {
		t.Fatalf("条目：%+v", items)
	}
	p := items[0].Text.Params
	if p["at"] != t0.Format(time.RFC3339) || p["graceSeconds"] != int64(600) || p["deadlineAt"] != deadline.Format(time.RFC3339) {
		t.Errorf("参数：%+v", p)
	}
	// 没在删除的没有这一节
	if e := Evidence(laneOf("pod", "data", "web-1", model.ChainRoleRoot), evidenceSnap(), evidenceWindow); len(e.Sections) != 2 {
		t.Errorf("没在删除：%+v", e.Sections)
	}
}
