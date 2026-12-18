package chain

import (
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func podLaneOf(ns, name string) *model.ChainLane {
	return &model.ChainLane{Key: "lane-" + ns + "/pod/" + name, Type: "pod", Entity: model.ChainEntity{Key: ns + "/pod/" + name, Kind: "pod", Namespace: ns, Name: name}}
}

func eventsSection(ev *model.LaneEvidence) *model.EvidenceSection {
	for i := range ev.Sections {
		if ev.Sections[i].Title.Code == insight.CodeEvidenceK8sEvents {
			return &ev.Sections[i]
		}
	}
	return nil
}

// Pod 还在：快照里的照旧，记下的里快照已经没有的补上并标 recorded（同一个原因与文字只出一条）
func TestEvidence_RecordedFillsExpiredEvents(t *testing.T) {
	snap := evidenceSnap()
	recorded := []aiops.IncidentK8sEvent{
		{InvolvedKind: "Pod", Namespace: "data", Name: "inventory-db-0", Type: "Normal", Reason: "Pulling", Message: `Pulling image "registry.example.com/pause:3.10"`, Count: 6, LastAt: t0.Add(4 * time.Minute)},
		{InvolvedKind: "Pod", Namespace: "data", Name: "inventory-db-0", Type: "Warning", Reason: "OOMKilling", Count: 6, LastAt: t0.Add(5 * time.Minute)}, // 快照里还有（文字同为空）
		{InvolvedKind: "Pod", Namespace: "data", Name: "web-1", Type: "Normal", Reason: "Killing", Count: 1, LastAt: t0},                                   // 别的 Pod
	}
	ev := EvidenceWithRecorded(podLaneOf("data", "inventory-db-0"), snap, evidenceWindow, recorded)
	sec := eventsSection(ev)
	if sec == nil || len(sec.Items) != 3 {
		t.Fatalf("快照里两条 + 记下的一条：%+v", sec)
	}
	got := []string{}
	for _, it := range sec.Items {
		got = append(got, it.Text.Params["reason"].(string)+map[bool]string{true: "(记下的)", false: ""}[it.Recorded])
	}
	if want := []string{"OOMKilling", "Pulling(记下的)", "Pulled"}; !reflect.DeepEqual(got, want) {
		t.Errorf("按最近倒序，记下的标出来：%v, want %v", got, want)
	}
}

// Pod 已经不在快照里：只有记下的；一条都没记下时不出这一节（与改版前一样）
func TestEvidence_RecordedWhenPodGone(t *testing.T) {
	snap := evidenceSnap()
	gone := podLaneOf("data", "inventory-db-1")
	recorded := []aiops.IncidentK8sEvent{{InvolvedKind: "Pod", Namespace: "data", Name: "inventory-db-1", Type: "Normal", Reason: "Killing", Count: 5, LastAt: t0}}
	sec := eventsSection(EvidenceWithRecorded(gone, snap, evidenceWindow, recorded))
	if sec == nil || len(sec.Items) != 1 || !sec.Items[0].Recorded || sec.Items[0].Text.Params["count"] != int64(5) {
		t.Fatalf("Pod 不在了只有记下的：%+v", sec)
	}
	if sec := eventsSection(EvidenceWithRecorded(gone, snap, evidenceWindow, nil)); sec != nil {
		t.Errorf("没记下的：不出这一节，%+v", sec)
	}
}

// 改版前的事件（没有记下的）：读出来与原来一样
func TestEvidence_NoRecordedSameAsBefore(t *testing.T) {
	snap := evidenceSnap()
	for _, lane := range []*model.ChainLane{podLaneOf("data", "inventory-db-0"), podLaneOf("data", "web-1"), podLaneOf("data", "gone-1")} {
		if a, b := Evidence(lane, snap, evidenceWindow), EvidenceWithRecorded(lane, snap, evidenceWindow, []aiops.IncidentK8sEvent{}); !reflect.DeepEqual(a, b) {
			t.Errorf("%s：没有记下的时与原来一样\n%+v\n%+v", lane.Entity.Name, a, b)
		}
		for _, sec := range Evidence(lane, snap, evidenceWindow).Sections {
			for _, it := range sec.Items {
				if it.Recorded {
					t.Errorf("%s：没有记下的就没有 recorded 的条目", lane.Entity.Name)
				}
			}
		}
	}
}

// 同一个原因几条文字不同的 K8s 事件各成一行：每行带上它自己最近一次的消息（独立字段，不拼进句子）；快照里的与记下的都带
func TestEvidence_EventRowsCarryMessage(t *testing.T) {
	snap := evidenceSnap()
	snap.Events = append(snap.Events,
		cluster.Event{Type: "Warning", Reason: "Failed", Message: `Failed to pull image "registry.example.com/app:1": 429 Too Many Requests`, Count: 85, InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "data", Name: "inventory-db-0"}, LastTimestamp: t0.Add(7 * time.Minute)},
		cluster.Event{Type: "Warning", Reason: "Failed", Message: "Error: ErrImagePull", Count: 85, InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "data", Name: "inventory-db-0"}, LastTimestamp: t0.Add(6 * time.Minute)},
	)
	recorded := []aiops.IncidentK8sEvent{{InvolvedKind: "Pod", Namespace: "data", Name: "inventory-db-0", Type: "Warning", Reason: "Failed", Message: "Error: ImagePullBackOff", Count: 40, LastAt: t0.Add(3 * time.Minute)}}
	sec := eventsSection(EvidenceWithRecorded(podLaneOf("data", "inventory-db-0"), snap, evidenceWindow, recorded))
	if sec == nil {
		t.Fatal("没有 K8s 事件一节")
	}
	got := map[string]bool{}
	for _, it := range sec.Items {
		if it.Text.Params["reason"] == "Failed" {
			got[it.Message] = it.Recorded
		}
	}
	want := map[string]bool{
		`Failed to pull image "registry.example.com/app:1": 429 Too Many Requests`: false,
		"Error: ErrImagePull":     false,
		"Error: ImagePullBackOff": true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("三行 Failed 各带自己的消息：%v, want %v", got, want)
	}
	for _, it := range sec.Items {
		if _, ok := it.Text.Params["message"]; ok {
			t.Errorf("消息不进句子的参数：%+v", it.Text)
		}
	}
}

// 记下的一行按消息类别合并（只差进程号这类会变的部分）：快照里还有同一类的，记下的那行不另出；对照：不同类的照补
func TestEvidence_RecordedSameClassNotRepeated(t *testing.T) {
	snap := evidenceSnap()
	snap.Events = append(snap.Events, cluster.Event{Type: "Warning", Reason: "Unhealthy", Count: 2, InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "data", Name: "inventory-db-0"},
		Message: "Readiness probe failed: dial tcp 10.0.0.9:5432: connect: connection refused", LastTimestamp: t0.Add(5 * time.Minute)})
	recorded := []aiops.IncidentK8sEvent{
		{InvolvedKind: "Pod", Namespace: "data", Name: "inventory-db-0", Type: "Warning", Reason: "Unhealthy", Message: "Readiness probe failed: dial tcp 10.0.0.5:5432: connect: connection refused", Count: 5, LastAt: t0.Add(5 * time.Minute)},
		{InvolvedKind: "Pod", Namespace: "data", Name: "inventory-db-0", Type: "Warning", Reason: "Unhealthy", Message: "Liveness probe failed: HTTP probe failed with statuscode: 500", Count: 1, LastAt: t0.Add(3 * time.Minute)},
	}
	sec := eventsSection(EvidenceWithRecorded(podLaneOf("data", "inventory-db-0"), snap, evidenceWindow, recorded))
	got := []string{}
	for _, it := range sec.Items {
		got = append(got, it.Message+map[bool]string{true: "(记下的)", false: ""}[it.Recorded])
	}
	want := []string{"", "Readiness probe failed: dial tcp 10.0.0.9:5432: connect: connection refused", "Liveness probe failed: HTTP probe failed with statuscode: 500(记下的)", ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("同一类不重复出、不同类照补：%q", got)
	}
}
