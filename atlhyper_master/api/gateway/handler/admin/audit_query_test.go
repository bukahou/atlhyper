package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

func TestParseAuditQuery(t *testing.T) {
	no := false
	cases := []struct {
		name    string
		query   string
		wantErr bool
		check   func(t *testing.T, o database.AuditQueryOpts)
	}{
		{"默认", "", false, func(t *testing.T, o database.AuditQueryOpts) {
			if o.Limit != 50 || o.Success != nil || o.Kind != "" {
				t.Errorf("got %+v", o)
			}
		}},
		{"只看失败", "success=false", false, func(t *testing.T, o database.AuditQueryOpts) {
			if o.Success == nil || *o.Success != no {
				t.Errorf("Success = %v", o.Success)
			}
		}},
		{"只看操作", "kind=operation", false, func(t *testing.T, o database.AuditQueryOpts) {
			if o.Kind != database.AuditKindOperation {
				t.Errorf("Kind = %q", o.Kind)
			}
		}},
		{"上限", "limit=1000", false, func(t *testing.T, o database.AuditQueryOpts) {
			if o.Limit != 200 {
				t.Errorf("Limit = %d", o.Limit)
			}
		}},
		{"success 写错", "success=yes", true, nil},
		{"kind 写错", "kind=everything", true, nil},
		{"since 写错", "since=yesterday", true, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q, _ := url.ParseQuery(c.query)
			o, err := parseAuditQuery(q)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if c.check != nil {
				c.check(t, o)
			}
		})
	}
}

type auditQueryStub struct {
	service.Query
	logs []*database.AuditLog
}

func (s auditQueryStub) ListAuditLogs(context.Context, database.AuditQueryOpts) ([]*database.AuditLog, error) {
	return s.logs, nil
}
func (s auditQueryStub) CountAuditLogs(context.Context, database.AuditQueryOpts) (int64, error) {
	return int64(len(s.logs)), nil
}

// 审计列表：填满时每个属性都合规；没有记录时 data 是空数组（不是 null）；参数写错返回 400
func TestAuditList_MatchesSpec(t *testing.T) {
	const path = "/api/v2/audit/logs"
	var row database.AuditLog
	contract.Fill(&row)
	row.CommandID = "cmd-1"
	row.CommandStatus = "failed" // 枚举字段用规格里的值（Fill 填的是 "x"）
	for _, c := range []struct {
		name string
		logs []*database.AuditLog
	}{{"有记录", []*database.AuditLog{&row}}, {"没有记录", nil}} {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			NewAuditHandler(auditQueryStub{logs: c.logs}, 180*24*time.Hour).List(rec, httptest.NewRequest(http.MethodGet, path+"?kind=operation&success=true", nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body)
			}
			contract.AssertValid(t, http.MethodGet, path, http.StatusOK, rec.Body.Bytes())
		})
	}
	rec := httptest.NewRecorder()
	NewAuditHandler(auditQueryStub{}, 180*24*time.Hour).List(rec, httptest.NewRequest(http.MethodGet, path+"?success=maybe", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("参数写错 status = %d, want 400", rec.Code)
	}
}

// 保留期折成天随列表下发；摘要按字符截，不把中文切坏
func TestAuditRetentionAndSummary(t *testing.T) {
	for d, want := range map[time.Duration]int{0: 0, -time.Hour: 0, 4320 * time.Hour: 180, 25 * time.Hour: 2} {
		if got := handler.RetentionDays(d); got != want {
			t.Errorf("retentionDays(%s) = %d, want %d", d, got, want)
		}
	}
	long := strings.Repeat("中", 120)
	got := summarizeRequest(long)
	if !utf8.ValidString(got) || got != strings.Repeat("中", 100)+"..." {
		t.Errorf("按字符截到 100 个：%q", got)
	}
}

// 「做了什么」写具体：指令类的操作带上是哪一种（调副本数、重启、换镜像…），AI / MCP 的工具调用带上工具名
func TestAuditListNamesOperationAndTool(t *testing.T) {
	logs := []*database.AuditLog{
		{ID: 1, Action: "execute", Resource: "deployment", Method: "POST", Path: "/api/v2/ops/deployments/scale"},
		{ID: 2, Action: "execute", Resource: "deployment", Method: "POST", Path: "/api/v2/ops/deployments/restart"},
		{ID: 3, Action: "read", Resource: "ai_tool", Method: "AI", Path: toolbase.AuditPathOf("query_cluster")},
		{ID: 4, Action: "update", Resource: "alert_condition", Method: "PUT", Path: "/api/v2/notify/conditions/cond-1"},
	}
	rec := httptest.NewRecorder()
	NewAuditHandler(auditQueryStub{logs: logs}, 0).List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/audit/logs", nil))
	body := rec.Body.String()
	for _, want := range []string{`"operation":"scale"`, `"operation":"restart"`, `"tool":"query_cluster"`} {
		if !strings.Contains(body, want) {
			t.Errorf("应有 %s：%s", want, body)
		}
	}
	if strings.Count(body, `"operation"`) != 2 || strings.Count(body, `"tool"`) != 1 {
		t.Errorf("别的记录不带：%s", body)
	}
}

func (s auditQueryStub) AuditTargetNames(_ context.Context, targets []database.AuditTarget, withConditionNames bool) map[database.AuditTarget]model.AuditTargetName {
	out := map[database.AuditTarget]model.AuditTargetName{}
	for _, t := range targets {
		switch {
		case t.Kind == "alert_condition" && t.Name == "cond-1" && withConditionNames:
			out[t] = model.AuditTargetName{Name: "支付慢"}
		case t.Kind == "incident_owner" && t.Name == "inc-1":
			out[t] = model.AuditTargetName{Name: "shop/api", SubjectType: "deployment"}
		}
	}
	return out
}

// 「对象」一栏：告警条件补上条件名（有通知设置的权限时；没有只给编号），事件补上主体；查不到的不补
func TestAuditListNamesTargets(t *testing.T) {
	logs := []*database.AuditLog{
		{ID: 1, Action: "update", Resource: "alert_condition", Method: "PUT", Path: "/api/v2/notify/conditions/cond-1", Target: &database.AuditTarget{Kind: "alert_condition", Name: "cond-1"}},
		{ID: 2, Action: "update", Resource: "incident_owner", Method: "POST", Path: "/api/v2/aiops/incidents/inc-1/claim", Target: &database.AuditTarget{Kind: "incident_owner", Name: "inc-1"}},
		{ID: 3, Action: "update", Resource: "incident_owner", Method: "POST", Path: "/api/v2/aiops/incidents/inc-gone/claim", Target: &database.AuditTarget{Kind: "incident_owner", Name: "inc-gone"}},
	}
	list := func(level int) string {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v2/audit/logs", nil)
		NewAuditHandler(auditQueryStub{logs: logs}, 0).List(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level})))
		return rec.Body.String()
	}
	body := list(middleware.RoleOperator)
	for _, want := range []string{`"targetName":{"name":"支付慢","subjectType":""}`, `"targetName":{"name":"shop/api","subjectType":"deployment"}`} {
		if !strings.Contains(body, want) {
			t.Errorf("应有 %s：%s", want, body)
		}
	}
	if strings.Count(body, `"targetName"`) != 2 {
		t.Errorf("查不到的不补：%s", body)
	}
	if body := list(middleware.RoleViewer); strings.Contains(body, "支付慢") || !strings.Contains(body, "shop/api") {
		t.Errorf("没有通知设置的权限：条件名不给，事件的主体照给：%s", body)
	}
}
