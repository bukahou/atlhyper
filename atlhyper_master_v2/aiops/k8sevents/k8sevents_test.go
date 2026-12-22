package k8sevents

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/testtools"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// k8sEvent 与 Agent 报上来的同形（ConvertEvent）：UID、事件对象自己的名字、对象、次数与首次 / 最近都由 K8s 记
func k8sEvent(uid, kind, ns, name, typ, reason, msg string, count int32, first, last time.Time) cluster.Event {
	return cluster.Event{
		CommonMeta: model_v3.CommonMeta{UID: uid, Name: name + "." + uid, Namespace: ns, Kind: "Event"},
		Type:       typ, Reason: reason, Message: msg, Count: count, FirstTimestamp: first, LastTimestamp: last,
		InvolvedObject: model_v3.ResourceRef{Kind: kind, Namespace: ns, Name: name, APIVersion: "v1"},
	}
}

var podA = Object{Kind: "Pod", Namespace: "shop", Name: "checkout-7d-a"}

func group(objects ...Object) []Group { return []Group{{IncidentID: "inc-co", Objects: objects}} }

// 成员对象：工作负载、它的 ReplicaSet（按快照里的上级）、成员 Pod、节点（不带命名空间）；不是 K8s 对象的成员不取
func TestObjectsOf_WorkloadReplicaSetsPodsNode(t *testing.T) {
	snap := &cluster.ClusterSnapshot{ReplicaSets: []cluster.ReplicaSet{
		{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-7d", OwnerKind: "Deployment", OwnerName: "checkout"}},
		{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "catalog-5f", OwnerKind: "Deployment", OwnerName: "catalog"}},
	}}
	got := ObjectsOf(snap, "shop/deployment/checkout", []string{"shop/pod/checkout-7d-a", "_cluster/node/node-a", "_cluster/logs/global", "shop/ingress/gateway"})
	want := []Object{{"Deployment", "shop", "checkout"}, {"ReplicaSet", "shop", "checkout-7d"}, podA, {"Node", "", "node-a"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("成员对象 = %v, want %v", got, want)
	}
}

// 正常的拉取镜像（Normal）也记；同一条在连续几轮里都在：只算一条、次数取 K8s 记的（不累加）；变大了才再写
func TestTracker_SameEventNotInflated(t *testing.T) {
	tr := NewTracker()
	pull := k8sEvent("u1", "Pod", "shop", "checkout-7d-a", "Normal", "Pulling", "Pulling image \"registry.example.com/pause:3.10\"", 3, t0, t0.Add(time.Minute))
	r1 := tr.Observe("c1", group(podA), []cluster.Event{pull}, testtools.List{})
	if len(r1) != 1 || r1[0].Count != 3 || r1[0].Type != "Normal" || r1[0].Reason != "Pulling" || !r1[0].FirstAt.Equal(t0) || !r1[0].LastAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("第一轮 = %+v", r1)
	}
	if r2 := tr.Observe("c1", group(podA), []cluster.Event{pull}, testtools.List{}); len(r2) != 0 {
		t.Fatalf("第二轮没变：不写，%+v", r2)
	}
	pull.Count, pull.LastTimestamp = 5, t0.Add(3*time.Minute)
	r3 := tr.Observe("c1", group(podA), []cluster.Event{pull}, testtools.List{})
	if len(r3) != 1 || r3[0].Count != 5 || !r3[0].LastAt.Equal(t0.Add(3*time.Minute)) || !r3[0].FirstAt.Equal(t0) {
		t.Fatalf("次数变大才写，且是 K8s 记的 5 不是 3+3+5：%+v", r3)
	}
}

// 同一个（对象、原因、文字）有两条 K8s 事件（各自计数）：相加；其中一条过期不在快照里了，它的次数照算
func TestTracker_TwoK8sEventsSameKey(t *testing.T) {
	tr := NewTracker()
	a := k8sEvent("u1", "Pod", "shop", "checkout-7d-a", "Warning", "BackOff", "Back-off restarting failed container", 4, t0, t0.Add(time.Minute))
	b := k8sEvent("u2", "Pod", "shop", "checkout-7d-a", "Warning", "BackOff", "Back-off restarting failed container", 2, t0.Add(2*time.Minute), t0.Add(4*time.Minute))
	r1 := tr.Observe("c1", group(podA), []cluster.Event{a, b}, testtools.List{})
	if len(r1) != 1 || r1[0].Count != 6 || !r1[0].FirstAt.Equal(t0) || !r1[0].LastAt.Equal(t0.Add(4*time.Minute)) {
		t.Fatalf("两条相加：%+v", r1)
	}
	b.Count, b.LastTimestamp = 3, t0.Add(5*time.Minute)
	r2 := tr.Observe("c1", group(podA), []cluster.Event{b}, testtools.List{})
	if len(r2) != 1 || r2[0].Count != 7 {
		t.Fatalf("a 过期了照算 4，b 变成 3：%+v", r2)
	}
}

// 测试工具名单的来源不记（与 K8s 事件落库同一个判断）；不是成员的对象不记；对照：同一份里成员的那条记
func TestTracker_TestToolSourceAndNonMembersSkipped(t *testing.T) {
	tr := NewTracker()
	tool := k8sEvent("u1", "Pod", "shop", "checkout-7d-a", "Normal", "Injected", "x", 1, t0, t0)
	tool.InvolvedObject.APIVersion = "tool.example.com/v1"
	other := k8sEvent("u2", "Pod", "shop", "catalog-1", "Warning", "BackOff", "y", 1, t0, t0)
	kept := k8sEvent("u3", "Pod", "shop", "checkout-7d-a", "Normal", "Killing", "Stopping container app", 1, t0, t0)
	rows := tr.Observe("c1", group(podA), []cluster.Event{tool, other, kept}, testtools.List{EventAPIPrefixes: []string{"tool.example.com/"}})
	if len(rows) != 1 || rows[0].Reason != "Killing" {
		t.Fatalf("只记成员的、来源不在名单里的：%+v", rows)
	}
}

// 节点的事件按名字对（K8s 里节点事件的 involvedObject 可能带也可能不带命名空间）
func TestTracker_NodeEventsMatchByName(t *testing.T) {
	tr := NewTracker()
	ev := k8sEvent("u1", "Node", "default", "node-a", "Normal", "Rebooted", "Node node-a has been rebooted", 1, t0, t0)
	rows := tr.Observe("c1", group(Object{Kind: "Node", Name: "node-a"}), []cluster.Event{ev}, testtools.List{})
	if len(rows) != 1 || rows[0].Namespace != "" || rows[0].Name != "node-a" {
		t.Fatalf("节点事件：%+v", rows)
	}
}

// 每起最多 200 行：先到先记（按首次先后，留最早的）；到上限后已有的行照常更新、新的不再记。文字截到 1 KB，类别按截断前的全文算
func TestTracker_CapAndMessageCut(t *testing.T) {
	tr := NewTracker()
	var events []cluster.Event
	for i := 0; i < aiops.IncidentK8sEventsMax+5; i++ {
		events = append(events, k8sEvent(fmt.Sprintf("u%03d", i), "Pod", "shop", "checkout-7d-a", "Normal", "Pulled", fmt.Sprintf("image %03d", i), 1,
			t0.Add(time.Duration(aiops.IncidentK8sEventsMax+5-i)*time.Second), t0.Add(time.Hour)))
	}
	rows := tr.Observe("c1", group(podA), events, testtools.List{})
	if len(rows) != aiops.IncidentK8sEventsMax {
		t.Fatalf("最多 %d 行：%d", aiops.IncidentK8sEventsMax, len(rows))
	}
	for _, r := range rows {
		if r.Message == "image 000" || r.Message == "image 004" {
			t.Fatalf("留最早的：最晚开始的 %q 不该记", r.Message)
		}
	}
	events[200].Count = 9 // 已记的一条（首次在前）次数变大
	events[0].Count = 9   // 没记上的那条（最晚）
	again := tr.Observe("c1", group(podA), events, testtools.List{})
	if len(again) != 1 || again[0].Message != "image 200" || again[0].Count != 9 {
		t.Fatalf("到上限后只更新已有的：%+v", again)
	}

	long := strings.Repeat("あ", 500) // 1500 字节
	tr2 := NewTracker()
	a := k8sEvent("u1", "Pod", "shop", "checkout-7d-a", "Warning", "Failed", long+"A", 1, t0, t0)
	b := k8sEvent("u2", "Pod", "shop", "checkout-7d-a", "Warning", "Failed", long+"B", 1, t0, t0)
	cut := tr2.Observe("c1", group(podA), []cluster.Event{a, b}, testtools.List{})
	if len(cut) != 2 || len(cut[0].Message) > aiops.IncidentK8sEventMessageMax || !strings.HasPrefix(long, cut[0].Message) || cut[0].MessageHash == cut[1].MessageHash {
		t.Fatalf("截到 1 KB 不切断字、全文不同的两条分开：%d 行，长度 %d", len(cut), len(cut[0].Message))
	}
}

// 事件不在这一轮的组里（恢复观察、关闭）：不再记；之前记过的状态也去掉
func TestTracker_RecoveredNotRecorded(t *testing.T) {
	tr := NewTracker()
	ev := k8sEvent("u1", "Pod", "shop", "checkout-7d-a", "Normal", "Killing", "Stopping container app", 1, t0, t0)
	if rows := tr.Observe("c1", group(podA), []cluster.Event{ev}, testtools.List{}); len(rows) != 1 {
		t.Fatalf("进行中记：%+v", rows)
	}
	ev.Count = 4
	if rows := tr.Observe("c1", nil, []cluster.Event{ev}, testtools.List{}); len(rows) != 0 {
		t.Fatalf("恢复之后不记：%+v", rows)
	}
}

// 同一对象同一原因、只差生成名后缀的两条按消息类别并成一行（与 K8s 事件落库同一个 cluster.EventMessageClass），次数相加；
// 对照：不同类别（状态码不同）仍各一行
func TestTracker_MergedByMessageClass(t *testing.T) {
	tr := NewTracker()
	rs := Object{Kind: "ReplicaSet", Namespace: "shop", Name: "checkout-7d"}
	a := k8sEvent("u1", "ReplicaSet", "shop", "checkout-7d", "Warning", "FailedCreate", `Error creating: pods "checkout-7d9f8c6b5d-x2k4p" is forbidden: exceeded quota`, 3, t0, t0.Add(time.Minute))
	b := k8sEvent("u2", "ReplicaSet", "shop", "checkout-7d", "Warning", "FailedCreate", `Error creating: pods "checkout-7d9f8c6b5d-q8w7z" is forbidden: exceeded quota`, 2, t0.Add(time.Minute), t0.Add(2*time.Minute))
	rows := tr.Observe("c1", group(rs), []cluster.Event{a, b}, testtools.List{})
	if len(rows) != 1 || rows[0].Count != 5 || !rows[0].FirstAt.Equal(t0) || !rows[0].LastAt.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("只差生成名后缀的两条并成一行、次数相加：%+v", rows)
	}
	if rows[0].MessageHash != cluster.EventMessageClass(a.Message) {
		t.Errorf("去重键与 K8s 事件落库同一个类别：%q", rows[0].MessageHash)
	}

	tr2 := NewTracker()
	c := k8sEvent("u3", "Pod", "shop", "checkout-7d-a", "Warning", "Unhealthy", "Liveness probe failed: HTTP probe failed with statuscode: 500", 1, t0, t0)
	d := k8sEvent("u4", "Pod", "shop", "checkout-7d-a", "Warning", "Unhealthy", "Liveness probe failed: HTTP probe failed with statuscode: 503", 1, t0, t0)
	if rows := tr2.Observe("c1", group(podA), []cluster.Event{c, d}, testtools.List{}); len(rows) != 2 {
		t.Fatalf("不同类别各一行：%+v", rows)
	}
}
