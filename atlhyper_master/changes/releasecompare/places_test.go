package releasecompare_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/service/query"
	"AtlHyper/model_v3/apm"
)

// calmEngine 引擎看着各个服务，风险分都不高
type calmEngine struct {
	aiops.Engine
	p *play
}

func (e calmEngine) GetEntityRisks(string, string, int) (out []*aiops.EntityRisk) {
	for _, a := range e.p.apps {
		out = append(out, &aiops.EntityRisk{EntityKey: aiops.ServiceKey(a.ns, a.name, ""), EntityType: "service", RiskLevel: "healthy"})
	}
	return out
}
func (calmEngine) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return nil, 0, nil
}
func (calmEngine) GetBaseline(string, string) *aiops.EntityBaseline { return nil }
func (calmEngine) GetGraph(string) *aiops.DependencyGraph           { return nil }

// place 一处怎么说一个服务
type place struct {
	status  string // 状态的代码
	metric  string // 写出来的那一项
	from    float64
	to      float64
	at      string
	headled string // 只有详情有：顶上那句
}

func (p *play) list() *model.ServiceListView {
	v, err := p.q.ListServiceRows(context.Background(), playCluster, nil, apm.ServiceScope{})
	if err != nil {
		p.t.Fatal(err)
	}
	return v
}

func (p *play) detail(name string) (*model.ServiceDetailView, *model.Insight) {
	p.t.Helper()
	d, err := p.q.GetServiceDetail(context.Background(), playCluster, "shop", name, nil, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	in, err := insight.NewInsightService(insight.Sources{Services: p.q}).Build(context.Background(), insight.Request{Scope: phrases.ScopeService, ClusterID: playCluster, Key: "shop/" + name, From: p.now(), To: p.now()})
	if err != nil {
		p.t.Fatal(err)
	}
	return d, in
}

func rowOf(v *model.ServiceListView, name string) model.ServiceRow {
	for _, r := range v.Items {
		if r.Name == name {
			return r
		}
	}
	return model.ServiceRow{}
}

// said 一行写出来的那一项
func saidOf(r model.ServiceRow) place {
	out := place{status: r.Status.Code}
	if r.Release != nil {
		w := r.Release.Worse[0]
		out.metric, out.to, out.at = w.Metric, w.After, r.Release.At
		if w.Before != nil {
			out.from = *w.Before
		}
	}
	return out
}

// 清单、详情、变更三处对同一个服务说的一样：清单写正常的，点进去不说变慢；点进去说变慢的，清单不写正常
func TestPlaces_ListAndDetailAgree(t *testing.T) {
	t.Parallel()
	releaseCodes := []string{phrases.CodeServiceReleaseSlower, phrases.CodeServiceReleaseSlowerUsual, phrases.CodeServiceReleaseErrors}
	for name, c := range map[string]struct {
		app    *playApp
		status string // 放到第 80 分钟
	}{
		"变慢":      {app("checkout").slow(shipped, 9999), model.ServiceReleaseWorse},
		"错误变多":    {app("checkout").fails(shipped, 9999), model.ServiceReleaseWorse},
		"没变":      {app("checkout"), model.ServiceOK},
		"变慢后自己好了": {app("checkout").slow(shipped, shipped+15), model.ServiceOK},
	} {
		t.Run(name, func(t *testing.T) {
			p := shipOne(t, c.app)
			seen := map[string]bool{}
			for m := shipped + 2; m <= shipped+40; m++ {
				p.until(m)
				row := rowOf(p.list(), "checkout")
				d, in := p.detail("checkout")
				seen[row.Status.Code] = true
				if a, b := saidOf(row), saidOf(d.Service); a != b {
					t.Fatalf("第 %d 分钟：清单 %+v，详情 %+v", m, a, b)
				}
				worse := false
				for _, code := range releaseCodes {
					worse = worse || in.Headline.Code == code
					for _, ph := range in.Detail {
						worse = worse || ph.Code == code
					}
				}
				if normal := row.Status.Code == model.ServiceOK; normal == worse || normal != (in.Headline.Code == phrases.CodeServiceOK) {
					t.Fatalf("第 %d 分钟：清单写 %s，点进去说 %s %v", m, row.Status.Code, in.Headline.Code, in.Detail)
				}
				if after := p.rows()[0].After; (after.Tone == model.ToneWarn) != (row.Status.Tone == model.ToneWarn) {
					t.Fatalf("第 %d 分钟：变更写 %s，清单写 %+v", m, sayAfter(after), row.Status)
				}
			}
			if !seen[c.status] || rowOf(p.list(), "checkout").Status.Code != c.status {
				t.Errorf("最后写 %s，要 %s", rowOf(p.list(), "checkout").Status.Code, c.status)
			}
		})
	}
}

// 写出来的数：什么时候发的、哪一项、从多少到多少
func TestPlaces_NumbersOnTheRow(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped, 9999)).until(shipped + 40)
	at := p.rows()[0].At
	if got, want := saidOf(rowOf(p.list(), "checkout")), (place{status: model.ServiceReleaseWorse, metric: "p95Ms", from: 60, to: 225, at: at}); got != want {
		t.Errorf("变慢：%+v，要 %+v", got, want)
	}
	_, in := p.detail("checkout")
	if h := in.Headline; h.Code != phrases.CodeServiceReleaseSlower || h.Params["beforeMs"] != 60.0 || h.Params["afterMs"] != 225.0 || h.Params["minutes"] != 30 || h.Params["at"] != at {
		t.Errorf("点进去：%+v", h)
	}
	e := shipOne(t, app("cart").fails(shipped, 9999)).until(shipped + 40)
	if got, want := saidOf(rowOf(e.list(), "cart")), (place{status: model.ServiceReleaseWorse, metric: "errorPct", from: 0, to: 8, at: e.rows()[0].At}); got != want {
		t.Errorf("错误变多：%+v，要 %+v", got, want)
	}
}

// 详情另说的几句：刚发布还在看、变差过已经好了、看不出好没好、没查到
func TestPlaces_DetailNotes(t *testing.T) {
	t.Parallel()
	last := func(p *play) string {
		_, in := p.detail("checkout")
		if in.Headline.Code != phrases.CodeServiceOK || len(in.Detail) == 0 {
			t.Errorf("顶上照说正常，后面补一句：%+v", in)
			return ""
		}
		return in.Detail[0].Code
	}
	p := shipOne(t, app("checkout").slow(shipped, shipped+15))
	if got := last(p.until(shipped + 5)); got != phrases.CodeServiceReleaseWatching {
		t.Errorf("刚发布：%s", got)
	}
	if got := last(p.until(shipped + 40)); got != phrases.CodeServiceReleaseRecovered {
		t.Errorf("好了：%s", got)
	}
	q := shipOne(t, app("checkout"))
	q.down = func(int) bool { return true }
	if got := last(q.until(shipped + 40)); got != phrases.CodeServiceReleaseUnread {
		t.Errorf("没查到：%s", got)
	}
	quiet := app("checkout").slow(shipped, 9999)
	quiet.perMin = between(shipped+32, 9999, .5, 20)
	if got := last(shipOne(t, quiet).until(shipped + 60)); got != phrases.CodeServiceReleaseUnclear {
		t.Errorf("看不出好没好：%s", got)
	}
}

// 发布卡片：算过的用存着的那一份、不再查；连发两版时前一版的「之后」只到后一版为止，不把后一版的数算进来
func TestPlaces_ReleaseCard(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped+8, 9999))
	p.until(shipped+7).ship("v2", "checkout")
	p.until(shipped + 45)
	card := releasecompare.NewReleaseComparer(releasecompare.Deps{Snapshots: p, Changes: p.q, APM: p, Now: p.now})
	asked := len(p.asked)
	got, err := card.ServiceReleases(context.Background(), playCluster, "shop", "checkout", p.now().Add(-2*time.Hour), p.now())
	if err != nil || len(got.Releases) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	second, first := got.Releases[0].Compare, got.Releases[1].Compare
	if row := rowOf(p.list(), "checkout").Release; second.Verdict.Status != model.ReleaseVerdictWorse || row == nil || second.After.P95Ms != row.Worse[0].After {
		t.Errorf("第二版：卡片 %+v，清单 %+v", second.After, row)
	}
	if first.Verdict.Status != model.ReleaseVerdictFewSamples || first.After.To != got.Releases[0].At || first.After.P99Ms > 200 {
		t.Errorf("第一版只看到第二版发布为止：%+v %+v", first.After, first.Verdict)
	}
	if n := len(p.asked) - asked; n != 2 {
		t.Errorf("只有没算过的第一版现查两段：查了 %d 次", n)
	}
}

// 依赖图上的方块与清单一样
func TestPlaces_MapAgrees(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped, 9999)).until(shipped + 20)
	m, err := p.q.GetServiceMap(context.Background(), playCluster, nil)
	if err != nil || len(m.Nodes) != 1 || m.Nodes[0].Status != rowOf(p.list(), "checkout").Status || m.Nodes[0].Status.Code != model.ServiceReleaseWorse {
		t.Errorf("%+v %v", m, err)
	}
	in, err := insight.NewInsightService(insight.Sources{Services: p.q}).Build(context.Background(), insight.Request{Scope: phrases.ScopeMap, ClusterID: playCluster, From: p.now(), To: p.now()})
	if err != nil || in.Headline.Code != phrases.CodeMapReleaseWorse || in.Headline.Params["first"] != "checkout" {
		t.Errorf("%+v %v", in, err)
	}
}

var _ insight.ServicesSource = (*query.QueryService)(nil)
