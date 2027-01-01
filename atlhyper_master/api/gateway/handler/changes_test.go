package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeChangesSvc struct {
	got   *model.ChangeListQuery
	items []model.ChangeItem
}

func (f *fakeChangesSvc) ListChanges(_ context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error) {
	f.got = &q
	if f.items == nil {
		f.items = []model.ChangeItem{}
	}
	return &model.ChangeListResponse{Items: f.items, Filters: model.ChangeFilters{Kinds: []string{"rollout"}, Origins: []string{"argocd"}}}, nil
}

func (f *fakeChangesSvc) ListChangeRows(ctx context.Context, q model.ChangeListQuery) (*model.ChangeRowsResponse, error) {
	out, err := f.ListChanges(ctx, q)
	res := &model.ChangeRowsResponse{Rows: changes.ReleaseRows(out.Items), Total: out.Total, Filters: out.Filters}
	if q.Zone != nil { // 头一条当平常事
		res.Days = []model.ChangeDay{{Date: "2026-11-30", Rows: res.Rows[1:], Routine: res.Rows[:1], Kinds: []model.ChangeCount{{Kind: res.Rows[0].Items[0].Kind, Count: 1}}}}
		res.Rows = []model.ChangeRow{}
	}
	return res, err
}

func (f *fakeChangesSvc) LatestChangeAt(context.Context, string, string) (map[string]time.Time, error) {
	return nil, nil
}

var hNow = time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)

func callChanges(t *testing.T, query string, level int, loggedIn bool) (*httptest.ResponseRecorder, *fakeChangesSvc) {
	t.Helper()
	svc := &fakeChangesSvc{}
	h := NewChangesHandler(svc)
	h.now = func() time.Time { return hNow }
	req := httptest.NewRequest(http.MethodGet, "/api/v2/changes?"+query, nil)
	p := middleware.Principal{Level: level}
	if loggedIn {
		p.UserID = 1
	}
	req = req.WithContext(middleware.WithPrincipal(req.Context(), p))
	rec := httptest.NewRecorder()
	h.List(rec, req)
	return rec, svc
}

func TestChanges_Defaults(t *testing.T) {
	rec, svc := callChanges(t, "cluster_id=c1", middleware.RoleMember, false)
	if rec.Code != http.StatusOK || svc.got == nil {
		t.Fatalf("status %d", rec.Code)
	}
	g := svc.got
	if !g.To.Equal(hNow) || !g.From.Equal(hNow.Add(-24*time.Hour)) || g.Limit != 50 || g.Kinds != nil || g.EntityKey != "" {
		t.Errorf("默认值 %+v", g)
	}
	if g.WithActor {
		t.Error("访客不该看到操作人")
	}
}

func TestChanges_WithoutRoutine(t *testing.T) {
	for query, want := range map[string]bool{"cluster_id=c1": false, "cluster_id=c1&without_routine=true": true} {
		if _, svc := callChanges(t, query, middleware.RoleMember, false); svc.got.WithoutRoutine != want {
			t.Errorf("%s：%v", query, svc.got.WithoutRoutine)
		}
	}
}

func TestChanges_ParsesFilters(t *testing.T) {
	rec, svc := callChanges(t, "cluster_id=c1&from=2026-11-30T03:00:00Z&to=2026-11-30T13:00:00%2B09:00&entity=shop/deployment/checkout&kinds=rollout,command&limit=10", 1, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body)
	}
	g := svc.got
	if !g.From.Equal(time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)) || !g.To.Equal(time.Date(2026, 11, 30, 4, 0, 0, 0, time.UTC)) || g.To.Location() != time.UTC {
		t.Errorf("时间（换成 UTC）：%v %v", g.From, g.To)
	}
	if g.EntityKey != "shop/deployment/checkout" || len(g.Kinds) != 2 || g.Kinds[1] != "command" || g.Limit != 10 || !g.WithActor {
		t.Errorf("筛选 %+v", g)
	}
}

func TestChanges_PagingNamespaceOrigins(t *testing.T) {
	rec, svc := callChanges(t, "cluster_id=c1&offset=50&namespace=shop&origins=argocd,unknown&kinds=setting_changed", middleware.RoleMember, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body)
	}
	g := svc.got
	if g.Offset != 50 || g.Namespace != "shop" || len(g.Origins) != 2 || g.Origins[1] != "unknown" || len(g.Kinds) != 1 || g.WithAudit {
		t.Errorf("%+v", g)
	}
	_, svc = callChanges(t, "cluster_id=c1", 2, true)
	if !svc.got.WithAudit {
		t.Error("2 级有审计权限")
	}
	_, svc = callChanges(t, "cluster_id=c1", 1, true)
	if svc.got.WithAudit {
		t.Error("1 级没有审计权限")
	}
}

func TestChanges_RejectsBadParams(t *testing.T) {
	cases := map[string]string{
		"缺 cluster_id":  "",
		"时间格式":          "cluster_id=c1&from=yesterday",
		"from 晚于 to":    "cluster_id=c1&from=2026-11-30T04:00:00Z&to=2026-11-30T03:00:00Z",
		"超过 30 天":       "cluster_id=c1&from=2026-10-01T00:00:00Z&to=2026-11-30T00:00:00Z",
		"limit 太大":      "cluster_id=c1&limit=500",
		"limit 不是数":     "cluster_id=c1&limit=x",
		"不认识的种类":        "cluster_id=c1&kinds=rollout,deleted",
		"entity 格式":     "cluster_id=c1&entity=checkout",
		"offset 太大":     "cluster_id=c1&offset=9999",
		"不认识的来源":        "cluster_id=c1&origins=argocd,chaos",
		"to 换成 UTC 后更早": "cluster_id=c1&from=2026-11-30T03:00:00Z&to=2026-11-30T04:00:00%2B09:00",
	}
	for name, query := range cases {
		rec, svc := callChanges(t, query, 3, true)
		if rec.Code != http.StatusBadRequest || svc.got != nil {
			t.Errorf("%s：status %d", name, rec.Code)
			continue
		}
		var body ViewError
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Code != CodeInvalidParams {
			t.Errorf("%s：body %s", name, rec.Body)
		}
	}
}

func TestChanges_ActorFollowsCommandsPermission(t *testing.T) {
	for level, want := range map[int]bool{middleware.RoleMember: false, 1: true, 2: true, 3: true} {
		_, svc := callChanges(t, "cluster_id=c1", level, true)
		if svc.got.WithActor != want {
			t.Errorf("level %d WithActor=%v want %v", level, svc.got.WithActor, want)
		}
	}
}

func TestParseTimeWindow_OnlyOneEnd(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x?to=2026-11-30T03:00:00Z", nil)
	from, to, err := ParseTimeWindow(req, time.Hour, hNow)
	if err != nil || !to.Equal(hNow.Add(-2*time.Hour)) || !from.Equal(hNow.Add(-3*time.Hour)) {
		t.Errorf("只给 to：%v %v %v", from, to, err)
	}
	req = httptest.NewRequest(http.MethodGet, "/x?from=2026-11-30T04:30:00Z", nil)
	from, to, err = ParseTimeWindow(req, time.Hour, hNow)
	if err != nil || !to.Equal(hNow) || !from.Equal(hNow.Add(-30*time.Minute)) {
		t.Errorf("只给 from：%v %v %v", from, to, err)
	}
	req = httptest.NewRequest(http.MethodGet, "/x?from=2026-10-31T05:00:00Z", nil)
	if _, _, err = ParseTimeWindow(req, time.Hour, hNow); err != nil {
		t.Errorf("正好 30 天应当可以：%v", err)
	}
}

// 单个对象不给时间窗时取整个保留期（抽屉写的是「最近 30 天」）；方案的两种可以筛
func TestChanges_EntityDefaultsToRetention(t *testing.T) {
	rec, svc := callChanges(t, "cluster_id=c1&entity=shop/deployment/checkout&kinds=plan_executed,plan_rolled_back", 1, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body)
	}
	if g := svc.got; !g.From.Equal(hNow.Add(-30*24*time.Hour)) || len(g.Kinds) != 2 {
		t.Errorf("单个对象的默认窗口 %+v", g)
	}
}

// 扩缩容的详情带上是谁调的与管它的 HPA（规格 ChangeDetail）
func TestChanges_ScaleDetailMatchesSpec(t *testing.T) {
	svc := &fakeChangesSvc{items: []model.ChangeItem{{ID: "1", At: "2026-12-05T01:02:03Z", Kind: "scale",
		Entity: model.ChangeEntity{Key: "shop/deployment/checkout", Kind: "deployment", Namespace: "shop", Name: "checkout"},
		Detail: json.RawMessage(`{"replicas":{"from":2,"to":3},"scaledBy":"hpa","hpa":"checkout"}`), Source: "k8s", Origin: "hpa"}}}
	h := NewChangesHandler(svc)
	h.now = func() time.Time { return hNow }
	req := httptest.NewRequest(http.MethodGet, "/api/v2/changes?cluster_id=c1", nil)
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{Level: middleware.RoleMember}))
	rec := httptest.NewRecorder()
	h.List(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/changes", http.StatusOK, rec.Body.Bytes())
}

// 谁执行的方案：库里记的是编号，页面上换成邮箱
func TestChanges_NamesForPages(t *testing.T) {
	svc := &fakeChangesSvc{items: []model.ChangeItem{{ID: "plan:p-1:executed", At: hNow.Format(time.RFC3339), Kind: "plan_executed", Actor: "#7"}, {ID: "cmd:1", At: hNow.Format(time.RFC3339), Kind: "command", Actor: "bob"}}}
	h := NewChangesHandler(svc)
	h.now = func() time.Time { return hNow }
	req := httptest.NewRequest(http.MethodGet, "/api/v2/changes?cluster_id=c1", nil)
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{Level: middleware.RoleOperator, UserID: 1}))
	rec := httptest.NewRecorder()
	middleware.WithPeopleNames(pageNames{})(http.HandlerFunc(h.List)).ServeHTTP(rec, req)
	if body := rec.Body.String(); !strings.Contains(body, `"actor":"lin@example.com"`) || !strings.Contains(body, `"actor":"bob"`) || strings.Contains(body, "#7") {
		t.Errorf("%s", body)
	}
}

// 按天分段：时区认 IANA 名，写错的拒绝；分在平常事里的一条，谁做的照样换成邮箱，收发合规格
func TestChanges_ByDay(t *testing.T) {
	svc := &fakeChangesSvc{items: []model.ChangeItem{
		{ID: "cmd:1", At: "2026-11-30T04:00:00Z", Kind: "command", Actor: "#7", Detail: json.RawMessage(`{}`), Source: "atlhyper", Origin: "atlhyper"},
		{ID: "cmd:2", At: "2026-11-30T03:00:00Z", Kind: "command", Actor: "#7", Detail: json.RawMessage(`{}`), Source: "atlhyper", Origin: "atlhyper"},
	}}
	h := NewChangesHandler(svc)
	h.now = func() time.Time { return hNow }
	call := func(query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/changes?cluster_id=c1&by_day=true"+query, nil)
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{Level: middleware.RoleOperator, UserID: 1}))
		rec := httptest.NewRecorder()
		middleware.WithPeopleNames(pageNames{})(http.HandlerFunc(h.List)).ServeHTTP(rec, req)
		return rec
	}
	rec := call("&tz=Asia/Tokyo")
	if rec.Code != http.StatusOK || svc.got.Zone.String() != "Asia/Tokyo" {
		t.Fatalf("%d %s，时区 %v", rec.Code, rec.Body, svc.got.Zone)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/changes", http.StatusOK, rec.Body.Bytes())
	if n := strings.Count(rec.Body.String(), "lin@example.com"); n != 2 {
		t.Errorf("两条都写邮箱：%d\n%s", n, rec.Body)
	}
	if rec := call("&tz=%2B09:00"); rec.Code != http.StatusBadRequest {
		t.Errorf("偏移写法不认：%d", rec.Code)
	}
}

// pageNames 编号 7 的那个人没有名字
type pageNames struct{}

func (pageNames) NameForPages(_ context.Context, recorded string) string {
	if recorded == "#7" {
		return "lin@example.com"
	}
	return recorded
}
