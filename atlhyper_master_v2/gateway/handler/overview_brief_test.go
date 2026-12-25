package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakeBriefer struct {
	out               *model.OverviewBrief
	err               error
	withInvestigation bool
	zone              string
}

func (f *fakeBriefer) Brief(_ context.Context, _ string, now time.Time, withInvestigation bool) (*model.OverviewBrief, error) {
	f.withInvestigation, f.zone = withInvestigation, now.Location().String()
	return f.out, f.err
}

// 简报按看的人的时区切「最近 7 天」：tz 带进 now 的时区；没给为 UTC；不是 IANA 名时 400
func TestOverviewBrief_ViewerZone(t *testing.T) {
	for query, want := range map[string]string{"cluster_id=c1&tz=Asia/Tokyo": "Asia/Tokyo", "cluster_id=c1": "UTC"} {
		b := &fakeBriefer{out: &model.OverviewBrief{}}
		rec := httptest.NewRecorder()
		NewOverviewBriefHandler(b).Brief(rec, httptest.NewRequest(http.MethodGet, "/api/v2/overview/brief?"+query, nil))
		if rec.Code != http.StatusOK || b.zone != want {
			t.Errorf("%s：%d %q", query, rec.Code, b.zone)
		}
	}
	rec := httptest.NewRecorder()
	NewOverviewBriefHandler(&fakeBriefer{}).Brief(rec, httptest.NewRequest(http.MethodGet, "/api/v2/overview/brief?cluster_id=c1&tz=%2B09:00", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("偏移写法不收：%d", rec.Code)
	}
}

func TestOverviewBrief_Responses(t *testing.T) {
	since, id, v := "2026-11-30T05:20:00Z", "inc-1", 1.24
	phrase := model.NewPhrase(insight.CodeKPISame, nil)
	row := func(id string) model.IncidentRow {
		return model.IncidentRow{Incident: &aiops.Incident{ID: id, State: aiops.StateIncident, Severity: "high", SubjectName: "checkout", SubjectType: "service", RiskBasis: "engine", Source: "condition", StartedAt: time.Now(), CreatedAt: time.Now(),
			OwnerStatus: "claimed", ConditionID: "c-1", ConditionName: "支付失败太多", Owner: &aiops.IncidentOwner{Name: "alice"}, Impacted: []aiops.IncidentLinkRef{}}, Cause: &model.IncidentCause{State: model.InvestigationStateFound}}
	}
	full := &model.OverviewBrief{State: model.BriefStateIncident, Pill: model.BriefPillIncident, Since: &since, GeneratedAt: "2026-11-30T05:32:00Z", Basis: []string{"metrics"},
		Tone: model.ToneCrit, Title: model.NewPhrase(insight.CodeBriefIncidentPlain, map[string]any{"subject": "checkout"}), Body: []model.Phrase{phrase},
		IncidentID: &id, Lead: &model.BriefLead{Incident: row(id), Advice: "关掉测试接口"}, Others: []model.IncidentRow{row("inc-2")}, Suggestions: []model.Phrase{model.NewPhrase(insight.CodeAskHowToFix, nil)},
		Calm: &model.BriefCalm{KPIs: []model.BriefKPI{{Key: "rps", Value: &v, Unit: "rps", Tone: model.ToneOK, Note: phrase}},
			Curve: model.BriefCurve{Minutes: []string{"2026-11-30T05:31:00Z", "2026-11-30T05:32:00Z"}, P95Ms: []*float64{&v, nil}, Usual: &model.BriefRange{LowMs: 1, HighMs: 2},
				Peak: &model.BriefPeak{At: since, Ms: 9, Minutes: 2, Back: true}, Releases: []model.BriefRelease{{At: since, Name: "shop"}}},
			Watch: model.BriefWatch{Items: []model.BriefWatchItem{{Type: "ingress", Host: "shop.example.com", Notes: []model.Phrase{model.NewPhrase(insight.CodeWatchSLOBelow, nil)}}}, Missing: []string{model.BriefPartRisk}}},
		Unavailable: []string{model.BriefPartRisk}}
	for name, c := range map[string]struct {
		query string
		b     *fakeBriefer
		code  int
	}{
		"成功":           {"cluster_id=c1", &fakeBriefer{out: full}, http.StatusOK},
		"缺 cluster_id": {"", &fakeBriefer{out: full}, http.StatusBadRequest},
		"还没有数据":        {"cluster_id=c1", &fakeBriefer{err: insight.ErrNotReady}, http.StatusNotFound},
		"失败":           {"cluster_id=c1", &fakeBriefer{err: errors.New("db")}, http.StatusInternalServerError},
	} {
		rec := httptest.NewRecorder()
		NewOverviewBriefHandler(c.b).Brief(rec, httptest.NewRequest(http.MethodGet, "/api/v2/overview/brief?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if name == "成功" {
			contract.AssertResponse(t, http.MethodGet, "/api/v2/overview/brief", http.StatusOK, rec.Body.Bytes(), "lead.incident.*", "others[].*") // 事件一行的各项在事件列表的接口里核对
			// 没登录的人：处理人、告警条件的名字都不给（与事件列表同一套）
			if body := rec.Body.String(); strings.Contains(body, "alice") || strings.Contains(body, "支付失败太多") {
				t.Errorf("没有权限也看到了处理人或条件名：%s", body)
			}
		}
	}
}

// 简报里调查那一句只对有 ai.analyze 的人取（调查结论是大模型写的话，与调查接口同一个权限）
func TestOverviewBrief_InvestigationByPermission(t *testing.T) {
	for _, c := range []struct {
		level int
		want  bool
	}{{middleware.RoleMember, false}, {middleware.RoleViewer, false}, {middleware.RoleOperator, true}} {
		b := &fakeBriefer{out: &model.OverviewBrief{}}
		req := httptest.NewRequest(http.MethodGet, "/api/v2/overview/brief?cluster_id=c1", nil)
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: c.level}))
		NewOverviewBriefHandler(b).Brief(httptest.NewRecorder(), req)
		if b.withInvestigation != c.want {
			t.Errorf("level %d：%v", c.level, b.withInvestigation)
		}
	}
}

// 集群还没有数据时给 no_snapshot（与别的接口一样）：页面据此写「还没有数据」，不写成没取到
func TestOverviewBrief_NotReadyCode(t *testing.T) {
	rec := httptest.NewRecorder()
	NewOverviewBriefHandler(&fakeBriefer{err: insight.ErrNotReady}).Brief(rec, httptest.NewRequest(http.MethodGet, "/api/v2/overview/brief?cluster_id=c1", nil))
	var body ViewError
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNotFound || body.Code != CodeNoSnapshot {
		t.Errorf("%d %+v", rec.Code, body)
	}
}
