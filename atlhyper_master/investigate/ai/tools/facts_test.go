package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 不给 window 时只按目标窗口回答（与 SLO 页的达标、预算同一个口径）；给了 window 才另带这段时间的读数，并写明是哪一段
func TestQuerySLODefaultsToTargetWindow(t *testing.T) {
	f := newQuestionFixture()
	got := askTool(t, f, "query_slo", `{}`, allowAll)
	if pathOf(got, "domains", 0, "targetWindow") != "7d" || pathOf(got, "domains", 0, "inViewWindow") != nil {
		t.Errorf("默认只按目标窗口：%v", pathOf(got, "domains", 0))
	}
	got = askTool(t, f, "query_slo", `{"window":"24h"}`, allowAll)
	if pathOf(got, "domains", 0, "viewWindow") != "24h" || pathOf(got, "domains", 0, "budget", "remainingPct") != float64(-100) {
		t.Errorf("给了窗口：另带这段时间的读数，预算仍按目标窗口：%v", pathOf(got, "domains", 0))
	}
}

// 分位数与目标同一个（P95，另有 P99）；不再给 P50 / P90
func TestQuerySLONoP50P90(t *testing.T) {
	out, err := execTool(context.Background(), newQuestionFixture().registry(), "c1", allowAll, "query_slo", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "p50") || strings.Contains(out, "p90") || !strings.Contains(out, "p95LatencyMs") {
		t.Errorf("分位数：%s", out)
	}
}

// 说明里列的每一项都在结果里（说明与返回同一份叫法表）
func TestQuerySLODescriptionMatchesFields(t *testing.T) {
	out, err := execTool(context.Background(), newQuestionFixture().registry(), "c1", allowAll, "query_slo", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	desc := sloDescription()
	for _, f := range sloFields {
		if !strings.Contains(desc, f.key) || !strings.Contains(out, `"`+f.key+`"`) {
			t.Errorf("说明里的 %s 在结果里没有：%s", f.key, out)
		}
	}
}

// 样例、被调的路径是内容级：没有 traces.read 时错误页的入口收到「不能看内容」（与页面同一条规则），结果标 contentHidden
func TestQueryErrorsDetailHidesContentWithoutTraces(t *testing.T) {
	f := newQuestionFixture()
	errs := &fixtureErrors{f: f, detail: &model.ErrorGroupDetail{Group: f.errors.Items[0], Locks: model.ErrorDetailLocks{Content: true, Logs: true}}}
	reg := toolkit.NewRegistry()
	reg.Register(errorsTool(Deps{Errors: errs}))
	noTraces := func(p string) bool { return p != toolkit.PermTracesRead && p != toolkit.PermLogsRead }
	if _, err := execTool(context.Background(), reg, "c1", noTraces, "query_errors", `{"action":"list"}`); err != nil {
		t.Fatal(err)
	}
	out, err := execTool(context.Background(), reg, "c1", noTraces, "query_errors", `{"action":"detail","fingerprint":"0123456789abcdef"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs.listContent) != 1 || errs.listContent[0] || errs.detailQ[0].CanReadContent || errs.detailQ[0].CanReadLogs {
		t.Errorf("没有 traces.read / logs.read 时不能看内容：%v %+v", errs.listContent, errs.detailQ)
	}
	if !strings.Contains(out, `"contentHidden":true`) {
		t.Errorf("结果要标内容已隐去：%s", out)
	}
	// 阳性对照：有权限时交出能看
	if _, err := execTool(context.Background(), reg, "c1", allowAll, "query_errors", `{"action":"list"}`); err != nil || !errs.listContent[1] {
		t.Errorf("有 traces.read 时能看内容：%v %v", errs.listContent, err)
	}
}

// 档超过通道上限时同样不交出内容（即使调用者有权限）
func TestQueryErrorsHidesContentAboveCeiling(t *testing.T) {
	f := newQuestionFixture()
	errs := &fixtureErrors{f: f}
	tool := errorsTool(Deps{Errors: errs})
	inv := testInvocation()
	inv.Allow, inv.Ceiling = allowAll, toolkit.S0Shape
	if _, err := tool.Call(toolkit.WithInvocation(context.Background(), inv), "c1", allowAll, []byte(`{"action":"list"}`)); err != nil {
		t.Fatal(err)
	}
	if errs.listContent[0] {
		t.Error("通道上限是形状档时不交出内容")
	}
}

func TestQueryErrorsRejectsBadFingerprint(t *testing.T) {
	reg := toolkit.NewRegistry()
	reg.Register(errorsTool(Deps{Errors: &fixtureErrors{f: newQuestionFixture()}}))
	if _, err := execTool(context.Background(), reg, "c1", allowAll, "query_errors", `{"action":"detail","fingerprint":"x"}`); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("指纹格式不对要拒绝：%v", err)
	}
}

// 「17:30 到 17:45 的报错」：按用户时区写的起止换成 UTC 交给 Agent
func TestQueryLogsAbsoluteWindowToUTC(t *testing.T) {
	runner := &recordingRunner{result: nil}
	reg := toolkit.NewRegistry()
	reg.Register(observeTools(Deps{Commands: runner, ToolTimeout: time.Second})...)
	start := time.Now().Add(-2 * time.Hour).In(time.FixedZone("JST", 9*3600)).Truncate(time.Minute)
	params := `{"start":"` + start.Format(time.RFC3339) + `","end":"` + start.Add(15*time.Minute).Format(time.RFC3339) + `"}`
	if _, err := execTool(context.Background(), reg, "c1", allowAll, "query_logs", params); err != nil {
		t.Fatal(err)
	}
	p := runner.reqs[0].Params
	if p["start_time"] != start.UTC().Format(time.RFC3339) || p["end_time"] != start.Add(15*time.Minute).UTC().Format(time.RFC3339) || p["since"] != nil {
		t.Errorf("起止要换成 UTC：%v", p)
	}
}

func TestRejectsSinceWithStart(t *testing.T) {
	now := time.Now()
	if _, err := commandWindow("1h", now.Add(-time.Hour).Format(time.RFC3339), now.Format(time.RFC3339), now); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("since 与 start / end 只给一种：%v", err)
	}
	if _, err := commandWindow("", now.Add(-time.Hour).Format(time.RFC3339), "", now); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("start 与 end 成对给：%v", err)
	}
}

func TestRejectsRangeOver24h(t *testing.T) {
	now := time.Now()
	_, err := commandWindow("", now.Add(-25*time.Hour).Format(time.RFC3339), now.Format(time.RFC3339), now)
	if !errors.Is(err, toolkit.ErrInvalidParams) || !strings.Contains(err.Error(), "24 小时") {
		t.Errorf("一段最长 24 小时，要写明边界：%v", err)
	}
	// 错误分组与错误页同一个上限（7 天）
	if _, _, err := absoluteOrSince("", now.Add(-48*time.Hour).Format(time.RFC3339), now.Format(time.RFC3339), time.Hour, errorsMaxWindow, now); err != nil {
		t.Errorf("错误分组可以查 2 天：%v", err)
	}
}

func TestRejectsOlderThanRetention(t *testing.T) {
	now := time.Now()
	start := now.Add(-8 * 24 * time.Hour)
	if _, err := commandWindow("", start.Format(time.RFC3339), start.Add(time.Hour).Format(time.RFC3339), now); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("早于保留期要拒绝：%v", err)
	}
	if _, err := commandWindow("", now.Add(time.Hour).Format(time.RFC3339), now.Add(2*time.Hour).Format(time.RFC3339), now); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("晚于现在要拒绝：%v", err)
	}
}

// 事件详情带条件盯的对象；调用别人出的错，没有 traces.read 时被调的路径隐去（与事件详情接口同一条规则）
func TestIncidentToolCarriesConditionTarget(t *testing.T) {
	f := newQuestionFixture()
	f.conditionTarget = model.ConditionTargetOfError("0123456789abcdef", &model.ErrorGroupBrief{Fingerprint: "0123456789abcdef",
		Service: "gateway", Namespace: "shop", Operation: "POST /history.v1.HistoryService/GetProgress", Call: true})
	noTraces := func(p string) bool { return p != toolkit.PermTracesRead }
	got := askTool(t, f, "get_incident", `{"incident_id":"inc-0000000000000001"}`, noTraces)
	if pathOf(got, "conditionTarget", "errorGroup", "fingerprint") != "0123456789abcdef" ||
		pathOf(got, "conditionTarget", "errorGroup", "operation") != "" || pathOf(got, "conditionTarget", "errorGroup", "operationHidden") != true {
		t.Errorf("没有 traces.read：%v", pathOf(got, "conditionTarget"))
	}
	got = askTool(t, f, "get_incident", `{"incident_id":"inc-0000000000000001"}`, allowAll)
	if pathOf(got, "conditionTarget", "errorGroup", "operation") != "POST /history.v1.HistoryService/GetProgress" {
		t.Errorf("有 traces.read：%v", pathOf(got, "conditionTarget"))
	}
	if pathOf(got, "conclusion", "rootCause") == nil || pathOf(got, "peakRisk") != float64(90) {
		t.Errorf("详情带事件自己的结论、风险分是百分制：%v", got)
	}
	// 没有 ai.analyze 时不给调查结论（与事件页同一档）
	got = askTool(t, f, "get_incident", `{"incident_id":"inc-0000000000000001"}`, func(p string) bool { return p != toolkit.PermAIAnalyze })
	if pathOf(got, "conclusion") != nil || pathOf(got, "conclusionHidden") != true {
		t.Errorf("没有 ai.analyze：%v", got)
	}
}

// 路由与服务名的对应：同一套规则（ResolveService / TracedName）
func TestQueryRoutingUsesSnapshotRules(t *testing.T) {
	f := newQuestionFixture()
	got := askTool(t, f, "query_routing", `{}`, allowAll)
	if _, err := json.Marshal(got); err != nil || pathOf(got, "count") == nil {
		t.Errorf("域名列表：%v", got)
	}
	got = askTool(t, f, "query_routing", `{"namespace":"shop","name":"gateway"}`, allowAll)
	if pathOf(got, "tracedName") != "gateway" {
		t.Errorf("服务的对应：%v", got)
	}
}

// 自定告警条件的名字与阈值：没有通知设置权限的调用人（对话里的 1 级、MCP 的低档账号）拿不到，与事件接口同一条规则
func TestIncidentToolsHideConditionSpecifics(t *testing.T) {
	const name, threshold = "示例条件名", "4 次 > 3 次"
	f := newQuestionFixture()
	f.incidents[0].Source, f.incidents[0].ConditionID, f.incidents[0].ConditionName = "condition", "cond-1", name
	f.incidentDetail = &aiops.IncidentDetail{Incident: *f.incidents[0],
		Evidence:     []aiops.IncidentEvidence{{Signal: aiops.SignalAlertCondition, Reason: "error_group.count_15m", Detail: "告警条件「" + name + "」：" + threshold}},
		TimelineView: []aiops.IncidentTimelineItem{{Kind: aiops.TimelineItemConditionMatched, Condition: name}}}
	noNotify := func(p string) bool { return p != aiops.ConditionSpecificsPermission }
	for _, c := range []struct{ tool, params string }{
		{"get_recent_incidents", `{}`},
		{"get_incident", `{"incident_id":"inc-0000000000000001"}`},
	} {
		raw, _ := json.Marshal(askTool(t, f, c.tool, c.params, noNotify))
		if strings.Contains(string(raw), name) || strings.Contains(string(raw), threshold) {
			t.Errorf("%s 没有通知设置权限时不应带条件名与阈值：%s", c.tool, raw)
		}
		if !strings.Contains(string(raw), `"conditionHidden":true`) {
			t.Errorf("%s 要说明条件名被隐去：%s", c.tool, raw)
		}
		if full, _ := json.Marshal(askTool(t, f, c.tool, c.params, allowAll)); !strings.Contains(string(full), name) {
			t.Errorf("%s 有权限时带条件名：%s", c.tool, full)
		}
	}
}

// 被调方的主机：没有链路权限的调用人拿不到，与事件接口同一条规则；数据库的种类照给
func TestIncidentToolsHidePeers(t *testing.T) {
	const host, address = "pay.example.net", "cache.shop"
	f := newQuestionFixture()
	f.incidents[0].Blamed = &aiops.DependencyBlame{Kind: aiops.SharedExternal, Name: host}
	f.incidents[0].CoGroup = &aiops.IncidentCoGroup{ID: "inc-0000000000000001", Representative: true, Size: 2, Kind: model.CoGroupKindDependency,
		Shared: &aiops.SharedObject{Kind: aiops.SharedDatabase, Name: "redis", Address: address, Source: true}}
	f.incidentDetail = &aiops.IncidentDetail{Incident: *f.incidents[0]}
	noTraces := func(p string) bool { return p != aiops.PeersPermission }
	for tool, params := range map[string]string{"get_recent_incidents": `{}`, "get_incident": `{"incident_id":"inc-0000000000000001"}`} {
		raw, _ := json.Marshal(askTool(t, f, tool, params, noTraces))
		full, _ := json.Marshal(askTool(t, f, tool, params, allowAll))
		for _, secret := range []string{host, address} {
			if strings.Contains(string(raw), secret) || !strings.Contains(string(full), secret) {
				t.Errorf("%s 给不给 %q 不对：%s", tool, secret, raw)
			}
		}
		if !strings.Contains(string(raw), `"redis"`) {
			t.Errorf("%s 种类照给：%s", tool, raw)
		}
	}
}

// 维护时段的名字：没有通知设置权限的调用人（对话、MCP）在列表与详情里都拿不到，与事件接口同一条规则；发布的工作负载名照给
func TestIncidentToolsHideWindowName(t *testing.T) {
	const name = "示例时段名"
	f := newQuestionFixture()
	f.incidents[0].Expected = &aiops.IncidentExpected{Kind: aiops.ExpectedKindWindow, Label: name, Ref: "7"}
	f.incidentDetail = &aiops.IncidentDetail{Incident: *f.incidents[0], TimelineView: []aiops.IncidentTimelineItem{
		{Kind: aiops.TimelineItemExpectedOverdue, Expected: &aiops.ExpectedOverdueDetail{Kind: aiops.ExpectedKindWindow, Label: name, Reason: aiops.OverdueWindowEnded}},
		{Kind: aiops.TimelineItemExpectedOverdue, Expected: &aiops.ExpectedOverdueDetail{Kind: aiops.ExpectedKindRollout, Label: "示例负载", Reason: aiops.OverdueStillDown}}}}
	noNotify := func(p string) bool { return p != aiops.ConditionSpecificsPermission }
	for _, c := range []struct {
		tool, params string
		hidden       int
	}{{"get_recent_incidents", `{}`, 1}, {"get_incident", `{"incident_id":"inc-0000000000000001"}`, 2}} {
		raw, _ := json.Marshal(askTool(t, f, c.tool, c.params, noNotify))
		if strings.Contains(string(raw), name) || strings.Count(string(raw), `"labelHidden":true`) != c.hidden {
			t.Errorf("%s 没有通知设置权限时不带时段名、标上隐去了：%s", c.tool, raw)
		}
		if c.tool == "get_incident" && !strings.Contains(string(raw), "示例负载") {
			t.Errorf("发布的工作负载名照给：%s", raw)
		}
		if full, _ := json.Marshal(askTool(t, f, c.tool, c.params, allowAll)); !strings.Contains(string(full), name) || strings.Contains(string(full), `"labelHidden":true`) {
			t.Errorf("%s 有权限时带时段名：%s", c.tool, full)
		}
	}
}
