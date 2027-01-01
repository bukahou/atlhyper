package query

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// reported 主控收到的一份快照：body 是 Station 送来的原文
func reported(t *testing.T, body string) *MiddlewareQuery {
	t.Helper()
	var snap cluster.ClusterSnapshot
	if err := json.Unmarshal([]byte(body), &snap); err != nil {
		t.Fatal(err)
	}
	return &MiddlewareQuery{store: &querytest.SnapStore{Snap: &snap}}
}

// 规格里写的每一个属性都给得出来
func TestListMiddleware_MatchesSpec(t *testing.T) {
	q := reported(t, `{"services":[{"summary":{"namespace":"shop","name":"cache"},"network":{"loadBalancerIngress":["198.51.100.7"]},"backends":{"summary":{},"endpoints":[
 {"targetRef":{"name":"cache-1"}},{"targetRef":{"name":"spare-0"}}]}},
 {"summary":{"namespace":"data","name":"main"},"network":{"loadBalancerIngress":["198.51.100.7"]},"backends":{"summary":{},"endpoints":[{"targetRef":{"name":"main-tidb-a"}}]}}],"pods":[{"summary":{"namespace":"shop","name":"cache-1"},"status":{"podIP":"10.0.0.1"}}],"middleware":`+querytest.MiddlewareReport+`}`)
	q.engine = querytest.IncidentsEngine{List: []*aiops.Incident{middlewareIncident("inc-1", "redis/cache", nil)}}
	got, err := q.ListMiddleware(t.Context(), "c1")
	if err != nil || got.State != model.MiddlewareListed || len(got.Systems) != 7 {
		t.Fatalf("%+v %v", got, err)
	}
	if users := got.Systems[slices.IndexFunc(got.Systems, func(s model.MiddlewareSystem) bool { return s.ID == "redis/shop/cache" })].Users; got.Troubled == 0 || len(users) != 1 || users[0].Service != "checkout" || users[0].ErrorPct != 10 {
		t.Errorf("谁在用 %+v", users)
	}
	of := func(id string) *model.MiddlewareSystem {
		return &got.Systems[slices.IndexFunc(got.Systems, func(s model.MiddlewareSystem) bool { return s.ID == id })]
	}
	if notes := of("mysql/data/notes"); len(notes.Access.Steps) != 3 || !strings.Contains(notes.Access.Steps[1].Text, "mysql.data.notes.password=CHANGE_ME") || of("mysql/data/stock").Access != nil || len(got.UnmatchedKeys) != 1 {
		t.Errorf("怎么给账号 %+v", notes.Access)
	}
	if orders := of("postgresql/data/orders"); !slices.Equal(orders.Primaries, []string{"orders-0"}) || orders.Main.Key != "connections" {
		t.Errorf("主是谁、清单上写哪个数 %+v", orders)
	}
	body, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/middleware", http.StatusOK, body, "insight.actions[].target.name") // 按钮上不写名字，前面那句已经写了
}

const redisOfStation = `{"id":"redis/shop/cache","kind":"redis","namespace":"shop","name":"cache","version":"8.0.1","state":"ok","instances":[
 {"pod":"cache-1","role":"redis","state":"ok","memoryBytes":100,"connections":12,"redis":{"primary":true,"evictionPolicy":"allkeys-lru","maxMemoryBytes":400,"hitPct":90}},
 {"pod":"cache-2","role":"redis","state":"ok","redis":{"primary":false,"replication":{"linkUp":true,"lagBytes":60}}}]}`

// 三种「没有」分得开：没有报、关着、一个都没有
func TestListMiddleware_WhyThereIsNone(t *testing.T) {
	for name, tc := range map[string]struct {
		snapshot string
		want     model.MiddlewareListState
		checked  bool
	}{
		"旧的 Station 不带这一项": {`{"clusterId":"c1","nodes":[],"platform":null}`, model.MiddlewareNotReported, false},
		"在看，一个都没有":         {`{"middleware":{"checkedAt":"2026-12-01T00:00:00Z","collecting":true,"systems":[]}}`, model.MiddlewareNone, true},
		"关着，一个都没有":         {`{"middleware":{"checkedAt":"2026-12-01T00:00:00Z","collecting":false,"systems":[]}}`, model.MiddlewareOff, true},
		"有":                {`{"middleware":{"checkedAt":"2026-12-01T00:00:00Z","collecting":true,"systems":[` + redisOfStation + `]}}`, model.MiddlewareListed, true},
	} {
		got, err := reported(t, tc.snapshot).ListMiddleware(t.Context(), "c1")
		if err != nil || got.State != tc.want || (got.CheckedAt != nil) != tc.checked || got.Systems == nil {
			t.Errorf("%s：得到 %+v %v，要 %s", name, got, err, tc.want)
			continue
		}
		body, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		contract.AssertValid(t, http.MethodGet, "/api/v2/observe/middleware", http.StatusOK, body)
	}
}

// 关着时认出来的照样列，一套都不当成有事
func TestListMiddleware_OffStillLists(t *testing.T) {
	got, err := reported(t, `{"middleware":{"checkedAt":"2026-12-01T00:00:00Z","systems":[{"id":"redis/shop/cache","kind":"redis","state":"not_collected","instances":[{"pod":"cache-0","role":"redis","state":"not_collected"}]}]}}`).ListMiddleware(t.Context(), "c1")
	if err != nil || got.State != model.MiddlewareOff || len(got.Systems) != 1 || got.Troubled != 0 || got.Systems[0].Status.Code != "not_collected" {
		t.Errorf("得到 %+v %v", got, err)
	}
}

// 有事的在前，没有数的在最后，一样的按编号
func TestListMiddleware_TroubledFirst(t *testing.T) {
	one := func(id, state string) string {
		return `{"id":"` + id + `","kind":"redis","state":"` + state + `","instances":[{"pod":"a","role":"redis","state":"` + state + `"}]}`
	}
	systems := []string{one("a-password", "needs_password"), one("b-ok", "ok"), strings.Replace(one("c-gone", "unreachable"), `"pod":"a"`, `"pod":"a","lastSeenAt":"2026-12-01T00:00:00Z"`, 1), one("g-never", "unreachable"), one("d-stopped", "not_running"), one("e-ok", "ok"), one("f-account", "needs_account")}
	got, err := reported(t, `{"middleware":{"collecting":true,"systems":[`+strings.Join(systems, ",")+`]}}`).ListMiddleware(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, s := range got.Systems {
		order = append(order, s.ID)
	}
	if want := "d-stopped c-gone b-ok e-ok a-password f-account g-never"; strings.Join(order, " ") != want || got.Troubled != 2 {
		t.Errorf("得到 %v，有事的 %d 套；要 %s", order, got.Troubled, want)
	}
}

// 还没有收到过这个集群的快照：不说「没有」
func TestListMiddleware_BeforeTheFirstSnapshot(t *testing.T) {
	if got, err := (&MiddlewareQuery{store: &querytest.SnapStore{}}).ListMiddleware(t.Context(), "c1"); !errors.Is(err, model.ErrSnapshotNotReady) {
		t.Errorf("得到 %+v %v", got, err)
	}
}
