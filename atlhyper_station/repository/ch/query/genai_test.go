package query

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// 用量只加问模型的段：外层 invoke_agent 也带用量，加进来会重复计数
func TestBuildGenAICallsQuery_TokensOnlyFromInference(t *testing.T) {
	q, args := buildGenAICallsQuery(repository.GenAIQueryOptions{Service: "chatbot", Since: time.Hour})
	for _, key := range []string{apm.GenAIAttrInputTokens, apm.GenAIAttrOutputTokens, apm.GenAIAttrCacheReadInputTokens,
		apm.GenAIAttrCacheCreationInputTokens, apm.GenAIAttrReasoningOutputTokens} {
		want := "sumIf(toInt64OrZero(" + sqlpart.SpanAttr(key) + "), op IN ('chat', 'text_completion', 'generate_content'))"
		if !strings.Contains(q, want) {
			t.Errorf("%s 要只在问模型的段上加：%s", key, want)
		}
	}
	// 两段式：服务与时间窗只用来找链路，外层对整条链路聚合（用途取这个服务最早的那一段）
	inner := q[strings.Index(q, "SELECT DISTINCT TraceId"):]
	if !strings.Contains(inner, "ServiceName = ?") || !strings.Contains(inner, sqlpart.SpanAttr(apm.GenAIAttrOperationName)+" != ''") {
		t.Errorf("内层按服务与大模型段找链路：%s", inner)
	}
	if len(args) != 1 || args[0] != "chatbot" {
		t.Errorf("相对时间不带参数，只有服务名：%v", args)
	}
	if !strings.Contains(q, "HAVING rounds > 0") {
		t.Error("同一条链路里没问过模型的服务不算一次调用")
	}
}

func TestGenAIWindows_OuterWider(t *testing.T) {
	_, innerArgs, _, outerArgs := genaiWindows(0, "2026-12-01T03:00:00Z", "2026-12-01T04:00:00Z")
	is, ie := innerArgs[0].(time.Time), innerArgs[1].(time.Time)
	os, oe := outerArgs[0].(time.Time), outerArgs[1].(time.Time)
	if !os.Before(is) || !oe.After(ie) || is.Sub(os) != genaiOuterSlack {
		t.Errorf("外层比内层各宽 %s：内 %s–%s 外 %s–%s", genaiOuterSlack, is, ie, os, oe)
	}
	_, _, outer, _ := genaiWindows(30*time.Minute, "", "")
	if outer[0] != "Timestamp >= now() - INTERVAL 5400 SECOND" {
		t.Errorf("相对时间：%v", outer)
	}
}

func TestBuildGenAICallSpansQuery_Content(t *testing.T) {
	without := buildGenAICallSpansQuery(false)
	if strings.Contains(without, "substringUTF8("+sqlpart.SpanAttr(apm.GenAIAttrInputMessages)) {
		t.Error("不查内容时不取提示词和回答")
	}
	with := buildGenAICallSpansQuery(true)
	if !strings.Contains(with, "substringUTF8("+sqlpart.SpanAttr(apm.GenAIAttrOutputMessages)+", 1, 16384)") {
		t.Error("查内容时每项按字符截到上限")
	}
	if !strings.Contains(without, "LIMIT 500") || !strings.Contains(without, "WHERE TraceId = ? AND ServiceName = ?") {
		t.Error("只看这条链路里这个服务的段，有上限")
	}
}

func TestParseFinishReasons(t *testing.T) {
	got := parseFinishReasons([]string{`["stop"]`, `["tool_calls","stop"]`, "length", "", `[""]`})
	if want := []string{"length", "stop", "tool_calls"}; !reflect.DeepEqual(got, want) {
		t.Errorf("JSON 数组与单个值都认、去重排序：%v", got)
	}
	if got := parseFinishReasons(nil); len(got) != 0 || got == nil {
		t.Errorf("没有时为空数组：%v", got)
	}
}

// 内容合计超过上限：后面的段不带内容并标出来，前面的照给
func TestCapGenAIContent(t *testing.T) {
	out := &apm.GenAICallSpans{Spans: []apm.GenAISpan{
		{SpanID: "a", InputMessages: strings.Repeat("x", 6)},
		{SpanID: "b"},
		{SpanID: "c", OutputMessages: strings.Repeat("y", 3)},
		{SpanID: "d", SystemInstructions: "z"},
	}}
	capGenAIContent(out, 8)
	if out.Spans[0].InputMessages == "" || out.Spans[2].OutputMessages != "" || out.Spans[3].SystemInstructions != "z" || !out.ContentTruncated {
		t.Errorf("%+v", out)
	}
	small := &apm.GenAICallSpans{Spans: []apm.GenAISpan{{InputMessages: "x"}}}
	if capGenAIContent(small, 8); small.ContentTruncated {
		t.Error("没超过不标")
	}
}

// 每天的用量按给的时区切天（没给时 UTC），时区作为参数传，不拼进 SQL
func TestGenAIDailyQuery_TimeZone(t *testing.T) {
	q, args := buildGenAIDailyQuery(repository.GenAIQueryOptions{TZ: "Asia/Tokyo", Since: 7 * 24 * time.Hour})
	if !strings.Contains(q, "toDate(startedAt, ?)") || len(args) == 0 || args[0] != "Asia/Tokyo" {
		t.Errorf("按时区切天：%v\n%s", args, q)
	}
	for _, want := range []string{"max(startedAt) AS lastAt", "argMax(TraceId, startedAt)", "argMax(callSpan, startedAt)"} {
		if !strings.Contains(q, want) {
			t.Errorf("没有带上最后一次调用 %s：%s", want, q)
		}
	}
	if _, args := buildGenAIDailyQuery(repository.GenAIQueryOptions{Since: time.Hour}); args[0] != "UTC" {
		t.Errorf("没给时区按 UTC：%v", args)
	}
}

// 只要一种用途的调用（「平时」按同一用途取，不先取最近 N 次再筛）：条件在按链路聚合之后，参数排在最后
func TestBuildGenAICallsQuery_UseFilter(t *testing.T) {
	q, args := buildGenAICallsQuery(repository.GenAIQueryOptions{Service: "chatbot", Namespace: "voice", Agent: "chatbot.reply", Since: time.Hour})
	if !strings.Contains(q, "HAVING rounds > 0 AND namespace = ? AND agentName = ?") {
		t.Errorf("按命名空间与智能体名筛：%s", q[strings.Index(q, "HAVING"):])
	}
	if !reflect.DeepEqual(args, []any{"chatbot", "voice", "chatbot.reply"}) {
		t.Errorf("参数顺序：%v", args)
	}
	q, args = buildGenAICallsQuery(repository.GenAIQueryOptions{Service: "chatbot", Entry: "POST /chat", Since: time.Hour})
	if !strings.Contains(q, "HAVING rounds > 0 AND agentName = '' AND entrySpan = ?") || !reflect.DeepEqual(args, []any{"chatbot", "POST /chat"}) {
		t.Errorf("没有智能体名时按入口段：%s %v", q[strings.Index(q, "HAVING"):], args)
	}
}

// 一次调用的结果按最终是否完成：查出 invoke_agent 段的个数与失败数、最后一轮问模型的结果；
// 工具的失败单独数（退回给模型的与真的出错分开），不进调用的出错原因
func TestBuildGenAICallsQuery_FinalOutcome(t *testing.T) {
	q, _ := buildGenAICallsQuery(repository.GenAIQueryOptions{Since: time.Hour})
	for _, want := range []string{
		"countIf(op = 'invoke_agent') AS agents",
		"countIf(op = 'invoke_agent' AND StatusCode = 'Error') AS agentsFailed",
		"AS lastInferStatus",
		"op != 'execute_tool' AND errType != '') AS errorTypes",
		"'invalid_params'", "AS toolReturned", "AS toolErrors",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("查询缺 %q", want)
		}
	}
	if strings.Contains(q, "failedSpans") {
		t.Error("不再按「有一段出错」算整次调用出错")
	}
}

// 找「有没有这个属性」的条件先问键：ClickHouse 按跳数索引整块跳过没有的，不必读出每一行的整份属性
func TestHasKeyBeforeValue(t *testing.T) {
	calls, _ := buildGenAICallsQuery(repository.GenAIQueryOptions{Since: 7 * 24 * time.Hour})
	logs, _ := errorLogsSubquery("", nil, []timeRange{{querytest.TestHour, querytest.TestHour.Add(time.Hour)}})
	for name, c := range map[string]struct{ query, must string }{
		"调用大模型的段": {calls, "mapContains(SpanAttributes, 'gen_ai.operation.name') AND SpanAttributes['gen_ai.operation.name'] != ''"},
		"带异常的日志":  {logs, "(mapContains(LogAttributes, 'exception.type') OR mapContains(LogAttributes, 'exception.message')) AND (LogAttributes['exception.type'] != ''"},
	} {
		if !strings.Contains(c.query, c.must) {
			t.Errorf("%s 缺 %q：%s", name, c.must, c.query)
		}
	}
}
