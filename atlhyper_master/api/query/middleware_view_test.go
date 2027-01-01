package query

import (
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

func systemOf(t *testing.T, list *model.MiddlewareList, id string) *model.MiddlewareSystem {
	t.Helper()
	i := slices.IndexFunc(list.Systems, func(s model.MiddlewareSystem) bool { return s.ID == id })
	if i < 0 {
		t.Fatalf("清单里没有 %s", id)
	}
	return &list.Systems[i]
}

func middlewareIncident(id, name string, resolved *time.Time) *aiops.Incident {
	return &aiops.Incident{ID: id, SubjectType: aiops.EntityMiddleware, SubjectNamespace: "shop", SubjectName: name, StartedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), ResolvedAt: resolved,
		What: &aiops.IncidentWhat{Middleware: &aiops.MiddlewareTrouble{Findings: []aiops.MiddlewareFact{{Code: model.MiddlewareStatusLinkDown}}}}}
}

// 页面直接照着画的几样都给得出来：一共用了多少、清单上写哪一个数、结论、出过的事
func TestListMiddleware_View(t *testing.T) {
	resolved := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
	q := reported(t, `{"services":[{"summary":{"namespace":"shop","name":"cache"},"backends":{"summary":{},"endpoints":[{"targetRef":{"name":"cache-1"}}]}}],"pods":[{"summary":{"namespace":"shop","name":"cache-1"},"status":{"podIP":"10.0.0.1"}}],"middleware":`+fullReport+`}`)
	q.engine = incidentsEngine{list: []*aiops.Incident{
		middlewareIncident("inc-1", "redis/cache", nil),
		{ID: "inc-2", SubjectType: "deployment", SubjectNamespace: "shop", SubjectName: "redis/cache"},
		middlewareIncident("inc-3", "redis/other", nil),
		middlewareIncident("inc-4", "redis/cache", &resolved),
	}}
	got, err := q.ListMiddleware(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	cache := systemOf(t, got, "redis/shop/cache")
	if cache.KindLabel != "Redis" || cache.Load == nil || cache.Load.PerSecond != 0.1 || cache.Load.ErrorPct != 10 || cache.Load.SlowestP95Ms != 4 {
		t.Errorf("%s %+v", cache.KindLabel, cache.Load)
	}
	if cache.Main == nil || cache.Main.Key != "connections" || cache.Main.Tone != model.ToneWarn { // 拒绝过连接，内存没有事
		t.Errorf("清单上写有事的那个：%+v", cache.Main)
	}
	if in := cache.Incidents; len(in) != 2 || in[0].ID != "inc-1" || in[0].ResolvedAt != nil || in[1].ID != "inc-4" || in[1].ResolvedAt == nil || in[0].Problem != model.MiddlewareStatusLinkDown {
		t.Errorf("%+v", in)
	}
	tidb := systemOf(t, got, "tidb/data/main")
	if tidb.Load != nil || tidb.Main == nil || tidb.Main.Key != "storage" || tidb.Incidents == nil || len(tidb.Incidents) != 0 {
		t.Errorf("没有人用、没有出过事：%+v", tidb)
	}
	if got.Insight.Headline.Code != phrases.CodeMiddlewareTrouble || got.Insight.Headline.Params["system"] != "Redis shop/cache" {
		t.Errorf("%+v", got.Insight)
	}
}

// 事件没有查成时是 null，不是没有出过事；别的照给
func TestListMiddleware_IncidentsUnread(t *testing.T) {
	q := reported(t, `{"middleware":`+fullReport+`}`)
	q.engine = incidentsEngine{err: errors.New("库读不了")}
	got, err := q.ListMiddleware(t.Context(), "c1")
	if err != nil || len(got.Systems) == 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if in := got.Systems[0].Incidents; in != nil {
		t.Errorf("%+v", in)
	}
}

// 按名字、种类都搜得到，指到清单里的编号
func TestSearchSnapshot_Middleware(t *testing.T) {
	snap := reported(t, `{"middleware":`+fullReport+`}`).store.(*snapStore).snap
	var found []string
	searchSnapshot(snap, func(name string, h model.SearchHit) {
		if h.Kind == model.SearchMiddleware {
			found = append(found, name+" "+h.Entity.ID+" "+h.Tone)
		}
	})
	if want := []string{"cache redis/shop/cache warn", "redis redis/shop/cache warn", "main tidb/data/main ", "tidb tidb/data/main "}; !slices.Equal(found[:min(len(want), len(found))], want) {
		t.Errorf("%q", found)
	}
}
