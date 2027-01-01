package casefile

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 代表的调查上下文：写明同一时刻这条检测在这几个对象上一起触发（对象与各自的检测目标），探测从集群里的 Agent 发出，让它找共同的原因
func TestDescribeCoGroup(t *testing.T) {
	at := time.Date(2026, 12, 7, 13, 10, 14, 0, time.UTC)
	rows := []*database.AIOpsIncident{casefiletest.ProbeIncident("inc-a", "a.example.com", at), casefiletest.ProbeIncident("inc-b", "b.example.com", at), casefiletest.ProbeIncident("inc-c", "c.example.com", at.Add(40*time.Second))}
	got := describeCoGroup(rows[0], rows, "")
	for _, want := range []string{"3 起", "从外面打不开", "a.example.com", "b.example.com", "c.example.com", "集群里的 Station", "共同的原因", "这一起是代表"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺「%s」：\n%s", want, got)
		}
	}
	if describeCoGroup(rows[0], nil, "") != "" {
		t.Error("不在组里：没有这一节")
	}
	member := describeCoGroup(rows[1], rows, "")
	if !strings.Contains(member, "代表是 inc-a") {
		t.Errorf("组员：写明代表是哪一起：\n%s", member)
	}
	_ = context.Background
}

// 节点组的上下文：写明哪台节点、这几起的对象都在它上面、请从节点本身找原因；组员（人点的调查）写代表是节点那一起
func TestDescribeCoGroup_Node(t *testing.T) {
	at := time.Date(2026, 12, 9, 9, 3, 34, 0, time.UTC)
	rows := casefiletest.NodeGroupRows(at, 3)
	got := describeCoGroup(rows[0], rows, "")
	for _, want := range []string{"节点 node-a", "不就绪或重启", "4 起", "Deployment ns-01/app-01", "这一起是代表", "节点本身", "按这台节点查变更"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺「%s」：\n%s", want, got)
		}
	}
	if strings.Contains(got, "同一组副本") || strings.Contains(got, "同一时刻") || strings.Contains(got, "关键证据") {
		t.Errorf("不按别的种类写：\n%s", got)
	}
	if member := describeCoGroup(rows[1], rows, ""); !strings.Contains(member, "代表是 inc-node") {
		t.Errorf("组员写代表是哪一起：\n%s", member)
	}
	skip := &aiops.InvestigationSkip{Reason: aiops.InvestigationSkipGrouped, GroupIncidentID: "inc-node", GroupSize: 4, GroupKind: "node"}
	if got := groupedSkipText(skip); got != "这一起与一台出事的节点归成一组（另外 3 起），只自动调查节点那一起（inc-node）" {
		t.Errorf("时间线给模型的一句：%q", got)
	}
}

// 副本组的上下文：写成「同一组副本先后出同样的事」，列出各起与开立时刻、相隔多久，让代表找共同的原因（不写成同一时刻同一条检测）
func TestDescribeCoGroup_Replicas(t *testing.T) {
	at := time.Date(2026, 12, 8, 2, 13, 41, 0, time.UTC)
	rows := []*database.AIOpsIncident{
		casefiletest.CrashIncident("inc-1", "cache-0", "inc-1", at), casefiletest.CrashIncident("inc-2", "cache-1", "inc-1", at.Add(8*time.Minute)),
		casefiletest.CrashIncident("inc-3", "cache-2", "inc-1", at.Add(10*time.Minute)),
	}
	got := describeCoGroup(rows[0], rows, "")
	for _, want := range []string{"同一组副本先后出同样的事", "3 起", "Pod shop/cache-0", "Pod shop/cache-2", "10 分钟之内", "这一起是代表", "共同的原因"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺「%s」：\n%s", want, got)
		}
	}
	for _, bad := range []string{"同一时刻", "检测目标"} {
		if strings.Contains(got, bad) {
			t.Errorf("副本组不写「%s」：\n%s", bad, got)
		}
	}
}
