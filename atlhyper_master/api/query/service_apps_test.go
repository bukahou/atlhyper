package query

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func appsOf(v *model.ServiceListView) (names []string) {
	for _, a := range v.Apps {
		name := a.App + "@" + a.EnvGroup
		if a.Singles {
			name = "singles"
		}
		names = append(names, name)
	}
	return names
}

// 清单的块与依赖图的框、总览的应用是同一种分法，合计也是同一个数
func TestServiceApps_SameAsHome(t *testing.T) {
	for _, trouble := range []bool{false, true} {
		f := fixtureViews(t, trouble)
		listed, count := map[string]model.ServiceApp{}, 0
		for _, a := range f.list.Apps {
			listed[a.App+"@"+a.EnvGroup] = a
			count += len(a.Services)
		}
		if count != len(f.list.Items) {
			t.Errorf("块里一共 %d 个，清单 %d 个", count, len(f.list.Items))
		}
		for _, h := range homeAppsOf(t, f).Apps {
			if len(h.Services) == 1 {
				continue
			}
			a, ok := listed[h.App+"@"+h.EnvGroup]
			if !ok || a.Total.RPS != h.RPS || a.Total.P95Ms != h.P95Ms || !slices.Equal(a.Total.Entries, h.Entries) || a.Tone != h.Tone || a.Troubled != h.Troubled || len(a.Services) != len(h.Services) {
				t.Errorf("总览 %+v\n清单 %+v", h, a)
			}
		}
	}
}

// 有问题的块最前；只有一个服务的合成一块，没有事时在最后，里面有出问题的排到没有问题的应用前面
func TestServiceApps_Order(t *testing.T) {
	calm := fixtureViews(t, false).list
	names := appsOf(calm)
	if names[len(names)-1] != "singles" || slices.Index(names, "shop@dev") < slices.Index(names, "shop@production") {
		t.Errorf("没有事时的先后：%v", names)
	}
	single := calm.Apps[len(calm.Apps)-1]
	if single.Total != nil || len(single.Services) != 3 || single.App != "" {
		t.Errorf("合成的那一块不写合计：%+v", single)
	}
	trouble := fixtureViews(t, true).list
	if first := trouble.Apps[0]; first.App != "shop" || first.EnvGroup != "dev" || first.Troubled == 0 || first.Services[0].Status.Tone == model.ToneOK {
		t.Errorf("出了事的不在最前：%v %+v", appsOf(trouble), first)
	}

	bad := model.ViewStatus{Tone: model.ToneCrit}
	rows := []model.ServiceRow{{Name: "alone", Namespace: "alone", Status: bad}, {Name: "a", Namespace: "pair", Status: model.ViewStatus{Tone: model.ToneOK}}, {Name: "b", Namespace: "pair", Status: model.ViewStatus{Tone: model.ToneOK}}}
	got := serviceApps(&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}, rows, nil)
	if len(got) != 2 || !got[0].Singles || got[0].Tone != model.ToneCrit {
		t.Errorf("单个的出了事要在前：%+v", got)
	}
}

// 合计只算收外面的：失败按请求多少摊，曲线按时刻加，缺一刻的不错位
func TestServiceApps_Total(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2027, 1, 1, 0, m, 0, 0, time.UTC) }
	ref := func(n string) apm.ServiceRef { return apm.ServiceRef{Namespace: "shop", Name: n} }
	row := func(n string, rps, errorPct, p95 float64) model.ServiceRow {
		return model.ServiceRow{Name: n, Namespace: "shop", RPS: rps, ErrorPct: errorPct, P95Ms: p95, Status: model.ViewStatus{Tone: model.ToneOK}}
	}
	node := func(n string) string { return apm.ServiceNodeID("shop", n, "") }
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMTopology: &apm.Topology{
		Nodes: []apm.TopologyNode{{Id: node("web"), Name: "web", Namespace: "shop"}, {Id: node("hooks"), Name: "hooks", Namespace: "shop"}, {Id: node("cart"), Name: "cart", Namespace: "shop"}},
		Edges: []apm.TopologyEdge{{Source: node("web"), Target: node("cart"), CallCount: 900, RPS: 1}, {Source: node("hooks"), Target: node("hooks"), CallCount: 9, RPS: 1}},
	}}}
	series := map[apm.ServiceRef]*cluster.APMServiceTimeSeries{
		ref("web"):   {Points: []cluster.APMTimePoint{{Timestamp: at(0), RPS: 1}, {Timestamp: at(1), RPS: 2}, {Timestamp: at(2), RPS: 3}}},
		ref("hooks"): {Points: []cluster.APMTimePoint{{Timestamp: at(2), RPS: 1}}},
		ref("cart"):  {Points: []cluster.APMTimePoint{{Timestamp: at(0), RPS: 50}}},
	}
	got := serviceApps(snap, []model.ServiceRow{row("web", 3, 4, 40), row("hooks", 1, 8, 90), row("cart", 5, 50, 900)}, series)
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	total := got[0].Total
	if total.RPS != 4 || total.ErrorPct != 5 || total.P95Ms != 90 || !slices.Equal(total.Entries, []string{"web", "hooks"}) || !slices.Equal(total.Series, []float64{1, 2, 4}) {
		t.Errorf("%+v", total)
	}
}
