package investigation

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

func oneCauseRows(kind string, shared *aiops.SharedObject, n int) []*database.AIOpsIncident {
	at := time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)
	happened := aiops.HappenedRecord{Latest: &aiops.Happened{At: at, Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "NotReady"}, Serving: &aiops.WorkloadReplicas{Desired: 2, Available: 0}}}.JSON()
	var rows []*database.AIOpsIncident
	for i := range n {
		rows = append(rows, &database.AIOpsIncident{ID: fmt.Sprintf("inc-%02d", i), Subject: fmt.Sprintf("shop/deployment/app-%02d", i), Severity: "high", State: "incident", StartedAt: at.Add(time.Duration(i) * time.Second),
			CoGroupID: "inc-00", CoGroupRule: cogroup.OneCauseRule(kind, shared), HappenedJSON: happened})
	}
	return rows
}

// 代表的材料里写清这几起是同一分钟一起坏的、各自什么样；说得出共同点就写出来、写明不是结论；源头已知的写是谁
func TestDescribeCoGroup_OneCause(t *testing.T) {
	db := &aiops.SharedObject{Kind: aiops.SharedDatabase, Name: "mysql:orders"}
	unlike := oneCauseRows(model.CoGroupKindTogether, nil, 3)
	unlike[1].HappenedJSON = aiops.HappenedRecord{Latest: &aiops.Happened{Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: "CrashLoopBackOff"},
		MemoryKill: &aiops.MemoryKill{Container: "app", Limit: "512Mi", Restarts: 6, Looping: true}}}.JSON()
	for _, c := range []struct {
		name string
		rows []*database.AIOpsIncident
		has  []string
		not  []string
	}{
		{"说不出共同点", oneCauseRows(model.CoGroupKindTogether, nil, 3), []string{"3 起本来互不相干", "同一分钟一起坏", "源头还不知道", "inc-01：Deployment shop/app-01，高，从 ", "2 个副本断了 2 个", "说不出共同的原因就写还不知道"}, []string{"共同点："}},
		{"各处的毛病不一样", unlike, []string{"可能是同一个原因，也可能只是碰巧", "inc-01：Deployment shop/app-01，高，从 ", "容器 app 内存到了上限 512Mi 被系统终止，一共重启过 6 次", "逐处核对它自己为什么坏", "不许只查了代表这一处就下「都是它带的」的结论"}, []string{"多半是同一个原因"}},
		{"看得出共同点", oneCauseRows(model.CoGroupKindTogether, db, 3), []string{"看得出的共同点：它们都调用数据库 mysql:orders（只是共同点，不是结论）"}, nil},
		{"共同的入口", oneCauseRows(model.CoGroupKindEntry, &aiops.SharedObject{Kind: "deployment", Namespace: "edge", Name: "tunnel"}, 4), []string{"都要经过的组件 Deployment edge/tunnel 坏了", "不要逐个去查各入口背后的服务"}, []string{"源头还不知道"}},
		{"共同的数据库", oneCauseRows(model.CoGroupKindDependency, db, 2), []string{"都在数据库 mysql:orders上，而它平时不是这样", "它自己的负载、锁、连接数"}, []string{"源头还不知道"}},
		{"太多的不全列", oneCauseRows(model.CoGroupKindTogether, nil, 40), []string{"40 起本来互不相干", "另外 15 起没有逐条列"}, []string{"inc-30"}},
	} {
		got := describeCoGroup(c.rows[0], c.rows, "")
		for _, want := range c.has {
			if !strings.Contains(got, want) {
				t.Errorf("%s：缺「%s」\n%s", c.name, want, got)
			}
		}
		for _, not := range c.not {
			if strings.Contains(got, not) {
				t.Errorf("%s：不该有「%s」\n%s", c.name, not, got)
			}
		}
		if member := describeCoGroup(c.rows[1], c.rows, ""); !strings.Contains(member, "代表是 inc-00") {
			t.Errorf("%s：组员没写代表是谁\n%s", c.name, member)
		}
	}
	for kind := range oneCauseKinds {
		if got := groupedSkipText(&aiops.InvestigationSkip{GroupIncidentID: "inc-00", GroupSize: 4, GroupKind: kind}); !strings.Contains(got, "另外 3 起") || strings.Contains(got, "同一条检测") {
			t.Errorf("%s：%s", kind, got)
		}
	}
}
