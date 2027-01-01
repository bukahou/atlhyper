package insight

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// 占比过半才说「主要」：1.4% 不是主要，换一句只说下游里最多的是谁；94.8% 照旧；不到 1% 不说；正好一半不算过半
func TestTimeInPhrase(t *testing.T) {
	cases := []struct {
		pct  float64
		code string
	}{
		{94.8, phrases.CodeServiceTimeIn},
		{50.1, phrases.CodeServiceTimeIn},
		{50, phrases.CodeServiceTimeInMinor},
		{1.4, phrases.CodeServiceTimeInMinor},
		{0.6, ""},
	}
	for _, c := range cases {
		p, ok := timeInPhrase("db", c.pct)
		if c.code == "" {
			if ok {
				t.Errorf("%v%%：不说，got %+v", c.pct, p)
			}
			continue
		}
		if !ok || p.Code != c.code || p.Params["callee"] != "db" || p.Params["pct"] != c.pct {
			t.Errorf("%v%%：got %+v，want %s", c.pct, p, c.code)
		}
	}
}

// 服务详情与链路页走同一处：1.4% 的下游不说「主要」
func TestServiceInsight_TimeInMinor(t *testing.T) {
	got := serviceInsight(&model.ServiceDetailView{Service: model.ServiceRow{Traced: true, P95Ms: 120, Status: stSlow},
		Callees: []model.ServiceCall{{Name: "db", TimeSharePct: 1.4}}})

	found := false
	for _, p := range got.Detail {
		if p.Code == phrases.CodeServiceTimeIn {
			t.Errorf("1.4%% 不是主要：%+v", got.Detail)
		}
		found = found || p.Code == phrases.CodeServiceTimeInMinor
	}
	if !found {
		t.Errorf("换一句说下游里最多的：%+v", got.Detail)
	}
}
