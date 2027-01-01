package admin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/operations"
	settingsquery "AtlHyper/atlhyper_master/api/query/settings"
	"AtlHyper/atlhyper_master/detect/maintenance"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

const weeklyWindowBody = `{"name":"每周重启路由器","clusterId":"","namespace":"","subject":"","kind":"weekly","weekdays":[1],"startTime":"07:00","durationMinutes":20,"timeZone":"Asia/Tokyo","enabled":true}`

// maintenanceHandler 真的服务层与 SQLite；now 是算状态用的时刻
func maintenanceHandler(t *testing.T, now time.Time) (*MaintenanceWindowHandler, *database.DB) {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return NewMaintenanceWindowHandler(
		settingsquery.NewNotifyQuery(settingsquery.NotifyRepos{Windows: db.MaintenanceWindows}, func() time.Time { return now }),
		operations.NewNotifyService(operations.NotifyRepos{Windows: db.MaintenanceWindows}, operations.RecentIdentity{})), db
}

func asOperator(handle http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		handle(w, r.WithContext(middleware.WithPrincipal(r.Context(), middleware.Principal{UserID: 1, Name: "alice", Level: middleware.RoleOperator})))
	}
}

// 从新建到删除走一遍：状态、这一次与下一次的起止、上限都由后端给；响应与规格一致
func TestMaintenanceWindows_Lifecycle(t *testing.T) {
	const list, one = "/api/v2/maintenance-windows", "/api/v2/maintenance-windows/{id}"
	h, _ := maintenanceHandler(t, time.Date(2026, 1, 4, 22, 5, 0, 0, time.UTC)) // 东京的周一 07:05
	check := func(rec *httptest.ResponseRecorder, method, path string, status int) map[string]any {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("%s %s：%d %s", method, path, rec.Code, rec.Body)
		}
		contract.AssertResponse(t, method, path, status, rec.Body.Bytes())
		return notifyBody(t, rec)
	}
	created := check(notifyCall(asOperator(h.Create), http.MethodPost, list, "", weeklyWindowBody), http.MethodPost, list, 201)["data"].(map[string]any)
	occurrence, _ := created["occurrence"].(map[string]any)
	if created["id"] != 1.0 || created["createdBy"] != "alice" || created["state"] != "active" || created["startTime"] != "07:00" || created["startsAt"] != nil ||
		occurrence["startsAt"] != "2026-01-04T22:00:00Z" || occurrence["endsAt"] != "2026-01-04T22:20:00Z" {
		t.Errorf("新建后带回状态与这一次的起止：%+v", created)
	}
	later := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	once := fmt.Sprintf(`{"name":"换硬盘","clusterId":"c1","namespace":"","subject":"","kind":"once","startsAt":%q,"endsAt":%q,"enabled":true}`,
		later.Format(time.RFC3339), later.Add(time.Hour).Format(time.RFC3339))
	if got := check(notifyCall(h.Create, http.MethodPost, list, "", once), http.MethodPost, list, 201)["data"].(map[string]any); got["state"] != "upcoming" || got["timeZone"] != nil || len(got["weekdays"].([]any)) != 0 {
		t.Errorf("一次性的用不上的字段为 null：%+v", got)
	}
	disabled := strings.Replace(weeklyWindowBody, `"enabled":true`, `"enabled":false`, 1)
	renamed := strings.Replace(weeklyWindowBody, "每周重启路由器", "改过名", 1)
	if got := check(notifyCall(h.Update, http.MethodPut, "/api/v2/maintenance-windows/1", "1", renamed), http.MethodPut, one, 200)["data"].(map[string]any); got["name"] != "改过名" || got["createdBy"] != "alice" {
		t.Errorf("改名，创建人不变：%+v", got)
	}
	rec := notifyCall(h.Update, http.MethodPut, "/api/v2/maintenance-windows/1", "1", disabled)
	contract.AssertValid(t, http.MethodPut, one, 200, rec.Body.Bytes())
	if got, _ := notifyBody(t, rec)["data"].(map[string]any); got["state"] != "disabled" || got["occurrence"] != nil {
		t.Errorf("停用的没有下一次：%s", rec.Body)
	}
	body := check(notifyCall(h.List, http.MethodGet, list, "", ""), http.MethodGet, list, 200)
	limits, _ := body["limits"].(map[string]any)
	if body["total"] != 2.0 || limits["maxDurationMinutes"] != 1440.0 || limits["maxWindows"] != float64(maintenance.MaxWindows) || limits["maxNameLength"] != 64.0 {
		t.Errorf("列表带填表要用的上限：%+v", body)
	}
	check(notifyCall(h.Delete, http.MethodDelete, "/api/v2/maintenance-windows/1", "1", ""), http.MethodDelete, one, 200)
	if body := check(notifyCall(h.List, http.MethodGet, list, "", ""), http.MethodGet, list, 200); body["total"] != 1.0 {
		t.Errorf("删掉后只剩一条：%+v", body)
	}
}

func TestMaintenanceWindows_Errors(t *testing.T) {
	const list, one = "/api/v2/maintenance-windows", "/api/v2/maintenance-windows/{id}"
	h, db := maintenanceHandler(t, time.Now())
	past := time.Now().Add(-2 * time.Hour).UTC()
	ended := fmt.Sprintf(`{"name":"昨天的","clusterId":"","namespace":"","subject":"","kind":"once","startsAt":%q,"endsAt":%q,"enabled":true}`,
		past.Format(time.RFC3339), past.Add(time.Hour).Format(time.RFC3339))
	for _, c := range []struct {
		name         string
		handle       http.HandlerFunc
		method, path string
		id, body     string
		status       int
	}{
		{"不是 JSON", h.Create, http.MethodPost, list, "", "{", 400},
		{"字段类型不对", h.Create, http.MethodPost, list, "", strings.Replace(weeklyWindowBody, "20", `"20"`, 1), 400},
		{"缺一项", h.Create, http.MethodPost, list, "", strings.Replace(weeklyWindowBody, `"subject":"",`, "", 1), 400},
		{"新建时已经结束", h.Create, http.MethodPost, list, "", ended, 400},
		{"编号不对", h.Update, http.MethodPut, one, "x", weeklyWindowBody, 400},
		{"改不存在的", h.Update, http.MethodPut, one, "9", weeklyWindowBody, 404},
		{"删不存在的", h.Delete, http.MethodDelete, one, "9", "", 404},
	} {
		rec := notifyCall(c.handle, c.method, c.path, c.id, c.body)
		if rec.Code != c.status {
			t.Errorf("%s：%d %s，要 %d", c.name, rec.Code, rec.Body, c.status)
			continue
		}
		contract.AssertResponse(t, c.method, c.path, c.status, rec.Body.Bytes())
	}
	for i := range maintenance.MaxWindows {
		if rec := notifyCall(h.Create, http.MethodPost, list, "", weeklyWindowBody); rec.Code != 201 {
			t.Fatalf("第 %d 条：%d %s", i, rec.Code, rec.Body)
		}
	}
	rec := notifyCall(h.Create, http.MethodPost, list, "", weeklyWindowBody)
	if rec.Code != http.StatusConflict {
		t.Errorf("到上限：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, list, 409, rec.Body.Bytes())

	// 有一条算不出来（库里被改坏）：整个列表报错，⛔ 不悄悄少列一条；错误里不带内部细节
	if _, err := db.Conn.ExecContext(context.Background(), `UPDATE maintenance_windows SET time_zone = 'Mars/Olympus' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if rec := notifyCall(h.List, http.MethodGet, list, "", ""); rec.Code != 500 || strings.Contains(rec.Body.String(), "Mars") {
		t.Errorf("算不出来：%d %s", rec.Code, rec.Body)
	}
}

// 新建的审计记录写着新时段的编号
func TestMaintenanceWindows_AuditTarget(t *testing.T) {
	h, _ := maintenanceHandler(t, time.Now())
	got := auditedTarget(t, "maintenance_window", "POST /api/v2/maintenance-windows", http.MethodPost, "/api/v2/maintenance-windows", weeklyWindowBody, h.Create)
	if got == nil || got.Kind != "maintenance_window" || got.Name != "1" {
		t.Errorf("审计对象：%+v", got)
	}
}
