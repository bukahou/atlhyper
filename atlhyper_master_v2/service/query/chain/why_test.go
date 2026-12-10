package chain

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
)

// 调查结论按实体键对：根因 > 排除 > 证实 > 不确定；对不上不给（退回规则）
func TestWhyFromInvestigation(t *testing.T) {
	const pod, node = "shop/pod/web-1", "_cluster/node/n1"
	f := model.InvestigationFindings{
		RootCause: model.InvestigationRoot{Statement: "内存上限太小", EntityKey: pod},
		Confirmed: []model.InvestigationPoint{{Statement: "被终止 6 次", Basis: "K8s 事件", EntityKey: pod}},
		RuledOut:  []model.InvestigationPoint{{Statement: "节点没有压力", Basis: "节点指标", EntityKey: node}},
		Open:      []model.InvestigationPoint{{Statement: "数据库慢不慢", Basis: "没有 db_stats", EntityKey: "shop/service/db"}},
	}
	cases := []struct {
		key  string
		code string
		tone model.Tone
	}{
		{pod, insight.CodeWhyInvestigationRoot, model.ToneCrit},
		{node, insight.CodeWhyInvestigationRuledOut, model.ToneOK},
		{"shop/service/db", insight.CodeWhyInvestigationOpen, model.ToneWarn},
		{"shop/service/other", "", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		got := WhyFromInvestigation(c.key, f)
		if c.code == "" {
			if got != nil {
				t.Errorf("%q：应对不上，得到 %+v", c.key, got)
			}
			continue
		}
		if got == nil || got.Phrase.Code != c.code || got.Tone != c.tone || got.Source != "investigation" {
			t.Errorf("%q：得到 %+v", c.key, got)
		}
	}

	noRoot := f
	noRoot.RootCause.EntityKey = ""
	if got := WhyFromInvestigation(pod, noRoot); got == nil || got.Phrase.Code != insight.CodeWhyInvestigationConfirmed || got.Phrase.Params["basis"] != "K8s 事件" {
		t.Errorf("根因对不上时用证实的那条：%+v", got)
	}
}

// 「为什么」与链上同一个算法：被终止次数是各标记 count 相加（与行上 ×N 同源）；比源头早的环说比源头早，不说被牵连
func TestWhyOf_SameAsChain(t *testing.T) {
	root := &model.ChainLane{Type: "pod", Role: model.ChainRoleRoot, Marks: []model.ChainMark{
		{Index: 3, Kind: "oom_killed", Count: 6}, {Index: 5, Kind: "backoff", Count: 2}, {Index: 6, Kind: "unhealthy", Count: 9},
	}}
	if got := whyOf(root, nil); got == nil || got.Phrase.Code != insight.CodeWhyRootKilled || got.Phrase.Params["count"] != 8 {
		t.Errorf("被终止或退避的次数按 count 相加（不算 unhealthy）：%+v", got)
	}

	lead, lag := -120, 90
	before := &model.ChainLane{Type: "service", Role: model.ChainRolePropagated, DelayFromRootSeconds: &lead, OnsetIndex: new(int)}
	if got := whyOf(before, nil); got == nil || got.Phrase.Code != insight.CodeWhyBeforeRoot || got.Phrase.Params["leadSeconds"] != 120 || got.Tone != model.ToneWarn {
		t.Errorf("比源头早 120 秒：%+v", got)
	}
	after := &model.ChainLane{Type: "service", Role: model.ChainRolePropagated, DelayFromRootSeconds: &lag, OnsetIndex: new(int)}
	if got := whyOf(after, nil); got == nil || got.Phrase.Code != insight.CodeWhyPropagated || got.Phrase.Params["delaySeconds"] != 90 {
		t.Errorf("比源头晚 90 秒：%+v", got)
	}
}

// 调查的结论引到证据栏时总带上把握（百分数），说法不写「证实」：把握不高的结论不当成定论
func TestWhyFromInvestigation_CarriesConfidence(t *testing.T) {
	const svc = "shop/service/web"
	f := model.InvestigationFindings{Confidence: 0.6, Confirmed: []model.InvestigationPoint{{Statement: "错误集中在某个接口", Basis: "链路", EntityKey: svc}}}
	got := WhyFromInvestigation(svc, f)
	if got == nil || got.Phrase.Params["pct"] != 60 {
		t.Fatalf("要带把握：%+v", got)
	}
	f.RootCause = model.InvestigationRoot{Statement: "x", EntityKey: svc}
	if got := WhyFromInvestigation(svc, f); got == nil || got.Phrase.Params["pct"] != 60 {
		t.Errorf("根因也带把握：%+v", got)
	}
}

// 调查结论的把握低于门槛时不放在证据栏顶上：「为什么」用规则那句，另标出调查对这一环有结论、把握多少、门槛多少
func TestInvestigationWhy_BelowConfidenceThreshold(t *testing.T) {
	const svc = "shop/service/web"
	f := model.InvestigationFindings{Confidence: 0.6, RootCause: model.InvestigationRoot{Statement: "x", EntityKey: svc}}
	why, held := InvestigationWhy(svc, f)
	if why != nil || held == nil || held.Pct != 60 || held.MinPct != 70 {
		t.Fatalf("把握 60%%：不当「为什么」，标出被压下：%+v %+v", why, held)
	}
	f.Confidence = 0.7
	if why, held := InvestigationWhy(svc, f); why == nil || held != nil || why.Phrase.Params["pct"] != 70 {
		t.Errorf("把握 70%%（到门槛）：照用调查的话：%+v %+v", why, held)
	}
	if why, held := InvestigationWhy("shop/service/other", f); why != nil || held != nil {
		t.Errorf("对不上这一环：都不给：%+v %+v", why, held)
	}
}

// 外部探测比源头早出问题：外部是从外面看到的症状、不是链上的一环，写成「外部先发现，比集群里最早出问题的一环早多久」，
// 不与源头的「集群里最早出问题的一环」打架
func TestWhy_ExternalEarlierThanRoot(t *testing.T) {
	idx, lead := 2, 212
	delay := -lead
	ext := &model.ChainLane{Type: "external", Role: model.ChainRoleContext, OnsetIndex: &idx, DelayFromRootSeconds: &delay}
	why := ExternalWhy(ext, ProbeWindow{})
	if why == nil || why.Phrase.Code != insight.CodeWhyExternalFirst || why.Phrase.Params["leadSeconds"] != lead || why.Tone != model.ToneWarn {
		t.Fatalf("外部先发现：%+v", why)
	}
	later := 30
	ext.DelayFromRootSeconds = &later
	if why := ExternalWhy(ext, ProbeWindow{}); why != nil && why.Phrase.Code == insight.CodeWhyExternalFirst {
		t.Errorf("外部晚于源头：不说先发现 %+v", why)
	}
}
