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
