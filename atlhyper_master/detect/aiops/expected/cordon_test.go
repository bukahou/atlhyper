package expected

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/nodedown"
	"AtlHyper/atlhyper_master/shared/aiops"
)

type fakeOutages map[string]nodedown.Episode

func (f fakeOutages) Current(_, node string) (nodedown.Episode, bool) {
	ep, ok := f[node]
	return ep, ok
}

func nodeQuery(node string, now time.Time) aiops.InterruptionQuery {
	return aiops.InterruptionQuery{ClusterID: "c1", Subject: aiops.EntityKey("", "node", node), Signal: aiops.SignalAnyOther, State: aiops.InterruptionDown, Now: now}
}

func TestCordonJudge_Contract(t *testing.T) {
	outages := fakeOutages{"node-1": {Node: "node-1", Since: at(0), Cordoned: true}, "node-2": {Node: "node-2", Since: at(0)}}
	runJudgeContract(t, judgeContract{judge: NewCordonJudge(outages), planned: nodeQuery("node-1", at(120)), unplanned: nodeQuery("node-2", at(120))})
}

func TestCordonJudge(t *testing.T) {
	ctx := context.Background()
	const quarter = 15 * 60
	if e, _ := NewCordonJudge(fakeOutages{}).Expect(ctx, nodeQuery("node-1", at(120))); e != nil {
		t.Errorf("节点没断、出的是别的问题：不认，得 %+v", e)
	}
	if e, _ := NewCordonJudge(fakeOutages{"node-1": {Since: at(0), Cordoned: true}}).Expect(ctx, aiops.InterruptionQuery{ClusterID: "c1", Subject: "shop/deployment/node-1", Now: at(120)}); e != nil {
		t.Errorf("不是节点：不认，得 %+v", e)
	}
	if e, _ := NewCordonJudge(fakeOutages{"node-1": {Since: at(0), Cordoned: true}}).Expect(ctx, nodeQuery("node-1", at(quarter))); e != nil {
		t.Errorf("已经断满十五分钟：按故障开，得 %+v", e)
	}
	recorded := aiops.ExpectedInterruption{Kind: aiops.ExpectedKindCordon, Ref: "node-1", Label: "node-1", Until: at(quarter)}
	for _, tc := range []struct {
		name    string
		episode *nodedown.Episode
		state   aiops.InterruptionState
		now     int
		verdict aiops.InterruptionVerdict
		reason  string
	}{
		{"满十五分钟还没回来", &nodedown.Episode{Since: at(0), Cordoned: true}, aiops.InterruptionDown, quarter + 10, aiops.InterruptionOverdue, aiops.OverdueNodeNotBack},
		{"第十四分钟回来，余波过了十五分钟", &nodedown.Episode{Since: at(0), BackAt: at(quarter - 60), Cordoned: true}, aiops.InterruptionDown, quarter + 60, aiops.InterruptionHold, ""},
		{"回来了，还有别的问题一直不好", nil, aiops.InterruptionDown, quarter + 10, aiops.InterruptionOverdue, aiops.OverdueOtherSignal},
		{"好了就能关，不等满十五分钟", nil, aiops.InterruptionUp, 600, aiops.InterruptionClosable, ""},
		{"回来又断，这一次没封锁", &nodedown.Episode{Since: at(500)}, aiops.InterruptionDown, 620, aiops.InterruptionOverdue, aiops.OverdueNotCovered},
		{"回来又断，还封锁着", &nodedown.Episode{Since: at(500), Cordoned: true}, aiops.InterruptionDown, quarter + 10, aiops.InterruptionHold, ""},
		{"主控重启后看不出当时封没封锁，但就是记下的那一次", &nodedown.Episode{Since: at(0)}, aiops.InterruptionDown, 600, aiops.InterruptionHold, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outages := fakeOutages{}
			if tc.episode != nil {
				outages["node-1"] = *tc.episode
			}
			q := nodeQuery("node-1", at(tc.now))
			q.State, q.OtherSignal = tc.state, true // 节点的信号不属于「没有可用副本」，引擎一律当成又出了别的
			if r := NewCordonJudge(outages).Review(ctx, recorded, q); r.Verdict != tc.verdict || r.Reason != tc.reason {
				t.Errorf("得 %+v，要 %s %s", r, tc.verdict, tc.reason)
			}
		})
	}
}
