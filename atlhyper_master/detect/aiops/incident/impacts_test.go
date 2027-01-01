package incident

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 被连带一栏的四种情况：有记录或取到过证据 = ok；都没有时归到过源头下 = under_root；算过而一类都没取到 = no_data；没算过 = not_recorded
func TestImpactsStatusOf(t *testing.T) {
	one := []aiops.IncidentAffected{{EntityKey: "shop/service/gateway"}}
	_, none := ImpactsView(nil, nil)
	_, some := ImpactsView(nil, []string{aiops.ImpactRoundEvaluated, aiops.ImpactSourceProbe})
	cases := []struct {
		name      string
		impacts   []aiops.IncidentAffected
		unchecked []string
		underRoot bool
		evaluated bool
		want      string
	}{
		{"有记录", one, none, false, true, aiops.ImpactsStatusOK},
		{"取到过探测、没有被连带的", nil, some, false, true, aiops.ImpactsStatusOK},
		{"归到源头下、自己没记录", nil, none, true, true, aiops.ImpactsStatusUnderRoot},
		{"算过、一类都没取到", nil, none, false, true, aiops.ImpactsStatusNoData},
		{"没算过（改版前就结束）", nil, none, false, false, aiops.ImpactsStatusNotRecorded},
	}
	for _, c := range cases {
		if got := ImpactsStatusOf(c.impacts, c.unchecked, c.underRoot, c.evaluated); got != c.want {
			t.Errorf("%s：%q，期望 %q", c.name, got, c.want)
		}
	}
	if len(some) != 2 || some[0] != aiops.ImpactSourceCallerEdge || some[1] != aiops.ImpactSourceIngressSLO {
		t.Errorf("没取到的类别不含「算过」那一条：%v", some)
	}
}
