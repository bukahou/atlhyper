package command

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// Master 生成、Agent 解析：同一份结构体往返不丢字段（键名只在结构体标签里）
func TestQueryParams_RoundTrip(t *testing.T) {
	in := QueryTracesParams{
		SubAction: TraceHTTPStats, Service: "gateway", Operation: "GET /x", MinDurationMs: 12.5,
		Limit: 100, Sort: TraceSortDurationDesc, StatusCode: "500", Method: "GET", Mode: "latency",
		TimeWindow: TimeWindow{StartTime: "2026-01-02T03:04:05Z", EndTime: "2026-01-02T04:04:05Z"},
	}
	var out QueryTracesParams
	if err := ParseParams(in.ToParams(), &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("往返后不一致:\n in %+v\nout %+v", in, out)
	}
	// 线上键名不变（与改造前的 map 写法一致）
	params := in.ToParams()
	for _, key := range []string{"sub_action", "service", "operation", "min_duration_ms", "limit", "sort", "status_code", "method", "mode", "start_time", "end_time"} {
		if _, ok := params[key]; !ok {
			t.Errorf("缺键 %s: %v", key, params)
		}
	}
}

// 类型不对时解析失败，⛔ 不按零值继续
func TestParseParams_WrongTypeFails(t *testing.T) {
	var p QueryLogsParams
	if err := ParseParams(map[string]any{"limit": "50"}, &p); err == nil {
		t.Fatal("limit 给了字符串应解析失败")
	}
}

var hourWindow = TimeWindow{StartTime: "2026-01-02T03:00:00Z", EndTime: "2026-01-02T04:00:00Z"}
var weekWindow = TimeWindow{StartTime: "2026-01-01T00:00:00Z", EndTime: "2026-01-08T00:00:00Z"}

func TestQueryTracesParams_Validate(t *testing.T) {
	cases := []struct {
		name string
		p    QueryTracesParams
		ok   bool
	}{
		{"默认子动作", QueryTracesParams{}, true},
		{"未知子动作", QueryTracesParams{SubAction: "drop_table"}, false},
		{"http_stats 缺 service", QueryTracesParams{SubAction: TraceHTTPStats}, false},
		{"service_series 有 service", QueryTracesParams{SubAction: TraceServiceSeries, Service: "a"}, true},
		{"limit 超上限", QueryTracesParams{Limit: MaxTraceLimit + 1}, false},
		{"limit 为负", QueryTracesParams{Limit: -1}, false},
		{"未知 mode", QueryTracesParams{SubAction: TraceCorrelations, Mode: "x"}, false},
		{"未知 sort", QueryTracesParams{Sort: "random"}, false},
		{"since 不是时长", QueryTracesParams{TimeWindow: TimeWindow{Since: "15"}}, false},
		{"since 为负", QueryTracesParams{TimeWindow: TimeWindow{Since: "-5m"}}, false},
		{"只给 start_time", QueryTracesParams{TimeWindow: TimeWindow{StartTime: "2026-01-02T03:04:05Z"}}, false},
		{"start 晚于 end", QueryTracesParams{TimeWindow: TimeWindow{StartTime: "2026-01-02T05:00:00Z", EndTime: "2026-01-02T04:00:00Z"}}, false},
		{"时间格式错", QueryTracesParams{TimeWindow: TimeWindow{StartTime: "yesterday", EndTime: "today"}}, false},
		{"error_groups 只给 since", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: TimeWindow{Since: "1h"}}, false},
		{"error_groups 一小时", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: hourWindow}, true},
		{"error_groups 超过 7 天", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: TimeWindow{StartTime: "2026-01-01T00:00:00Z", EndTime: "2026-01-08T00:00:01Z"}}, false},
		{"error_groups 指定一种缺 operation", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: hourWindow, Group: true, Service: "a"}, false},
		{"error_groups 指定分桶宽度", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: weekWindow, Group: true, Series: true, Service: "a", Operation: "b", StepSeconds: 300}, true},
		{"error_groups 只认 span 事件的类型（一种）", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: hourWindow, Group: true, Service: "a", Operation: "b", EventTypesOnly: true}, true},
		{"error_groups 只认 span 事件的类型要与 group 一起", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: hourWindow, EventTypesOnly: true}, false},
		{"error_groups 分桶宽度不带 group", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: hourWindow, Series: true, StepSeconds: 60}, false},
		{"error_groups 分桶宽度不是整分钟", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: hourWindow, Group: true, Series: true, Service: "a", Operation: "b", StepSeconds: 90}, false},
		{"error_groups 分桶太多", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: weekWindow, Group: true, Series: true, Service: "a", Operation: "b", StepSeconds: 60}, false},
		{"error_groups 指定一种（类型为空）", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: hourWindow, Group: true, Service: "a", Operation: "GET /"}, true},
		{"error_groups 过去 8 天", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: hourWindow, BaselineDays: 8}, false},
		{"error_groups 样例 11 条", QueryTracesParams{SubAction: TraceErrorGroups, TimeWindow: hourWindow, Samples: 11}, false},
		{"按一类状态码", QueryTracesParams{StatusClass: "5xx"}, true},
		{"状态码类不认识", QueryTracesParams{StatusClass: "6xx"}, false},
		{"状态码类写成具体码", QueryTracesParams{StatusClass: "503"}, false},
		{"状态码与类只能给一个", QueryTracesParams{StatusCode: "503", StatusClass: "5xx"}, false},
		{"状态码类只给 list_traces", QueryTracesParams{SubAction: TraceHTTPStats, Service: "a", StatusClass: "5xx"}, false},
		{"genai_calls 不必给 service", QueryTracesParams{SubAction: TraceGenAICalls}, true},
		{"genai_call 缺 trace_id", QueryTracesParams{SubAction: TraceGenAICall, Service: "a"}, false},
		{"genai_content 缺 service", QueryTracesParams{SubAction: TraceGenAIContent, TraceID: "t1"}, false},
		{"genai_call 齐全", QueryTracesParams{SubAction: TraceGenAICall, Service: "a", TraceID: "t1"}, true},
		{"trace_id 过长", QueryTracesParams{SubAction: TraceGenAICall, Service: "a", TraceID: string(make([]byte, 129))}, false},
	}
	for _, c := range cases {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: Validate() = %v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestQueryLogsParams_Validate(t *testing.T) {
	cases := []struct {
		name string
		p    QueryLogsParams
		ok   bool
	}{
		{"列表", QueryLogsParams{Limit: 50, TimeWindow: TimeWindow{Since: "1h"}}, true},
		{"直方图", QueryLogsParams{SubAction: LogsHistogram}, true},
		{"未知子动作", QueryLogsParams{SubAction: "tail"}, false},
		{"limit 超上限", QueryLogsParams{Limit: MaxLogLimit + 1}, false},
		{"offset 为负", QueryLogsParams{Offset: -1}, false},
		{"往前翻到上限为止", QueryLogsParams{Limit: 50, Offset: MaxLogRows - 50}, true},
		{"往前翻超过上限", QueryLogsParams{Limit: 50, Offset: MaxLogRows - 49}, false},
		{"只要应用日志", QueryLogsParams{Kind: LogKindApp}, true},
		{"两类都要", QueryLogsParams{Kind: LogKindAll}, true},
		{"不认识的日志类别", QueryLogsParams{Kind: "container"}, false},
	}
	for _, c := range cases {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: Validate() = %v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestQueryMetricsParams_Validate(t *testing.T) {
	cases := []struct {
		name string
		p    QueryMetricsParams
		ok   bool
	}{
		{"默认汇总", QueryMetricsParams{}, true},
		{"get_node 缺节点", QueryMetricsParams{SubAction: MetricsGetNode}, false},
		{"get_series 缺指标", QueryMetricsParams{SubAction: MetricsGetSeries, NodeName: "n1"}, false},
		{"get_history", QueryMetricsParams{SubAction: MetricsGetHistory, NodeName: "n1", Since: "24h"}, true},
		{"node_disk_fullest 缺节点", QueryMetricsParams{SubAction: MetricsNodeDiskFullest, Since: "168h"}, false},
		{"node_disk_fullest", QueryMetricsParams{SubAction: MetricsNodeDiskFullest, NodeName: "n1", Since: "168h"}, true},
		{"capacity_daily", QueryMetricsParams{SubAction: MetricsCapacityDaily, Since: "192h"}, true},
		{"capacity_usage 超过 8 天", QueryMetricsParams{SubAction: MetricsCapacityUsage, Since: "240h"}, false},
		{"capacity_usage 不给窗口", QueryMetricsParams{SubAction: MetricsCapacityUsage}, true},
		{"未知子动作", QueryMetricsParams{SubAction: "delete"}, false},
		{"get_runtime 缺 service", QueryMetricsParams{SubAction: MetricsGetRuntime}, false},
		{"get_runtime 齐全", QueryMetricsParams{SubAction: MetricsGetRuntime, Service: "checkout", Namespace: "shop", StartTime: "2026-12-01T00:00:00Z", EndTime: "2026-12-01T01:00:00Z"}, true},
		{"get_runtime 只给 start_time", QueryMetricsParams{SubAction: MetricsGetRuntime, Service: "checkout", StartTime: "2026-12-01T00:00:00Z"}, false},
	}
	for _, c := range cases {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: Validate() = %v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestTimeWindow_SinceOr(t *testing.T) {
	if got := (TimeWindow{}).SinceOr(15 * time.Minute); got != 15*time.Minute {
		t.Errorf("没给 since 时取默认，得到 %v", got)
	}
	if got := (TimeWindow{Since: "2h"}).SinceOr(15 * time.Minute); got != 2*time.Hour {
		t.Errorf("since=2h 得到 %v", got)
	}
}

func TestQueryTraceDetailParams_Validate(t *testing.T) {
	if (QueryTraceDetailParams{}).Validate() == nil {
		t.Error("trace_id 为空应拒绝")
	}
	if (QueryTraceDetailParams{TraceID: "4bf92f3577b34da6a3ce929d0e0e4736"}).Validate() != nil {
		t.Error("合法 trace_id 被拒")
	}
}

// 按时区切天只给 genai_uses，时区名只认 IANA 写法的字符（执行方据此拼进 ClickHouse 的 toDate）
func TestQueryTracesParams_TZ(t *testing.T) {
	for _, c := range []struct {
		p  QueryTracesParams
		ok bool
	}{
		{QueryTracesParams{SubAction: TraceGenAIUses, TZ: "Asia/Tokyo"}, true},
		{QueryTracesParams{SubAction: TraceGenAIUses, TZ: "America/Argentina/Buenos_Aires"}, true},
		{QueryTracesParams{SubAction: TraceGenAIUses, TZ: "Asia/Tokyo'); DROP"}, false},
		{QueryTracesParams{SubAction: TraceListServices, TZ: "Asia/Tokyo"}, false},
	} {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%+v：%v", c.p, err)
		}
	}
}

// genai_calls 可以只要一种用途的调用（agent 与 entry 二选一；别的子动作不认）
func TestQueryTracesParams_UseFilter(t *testing.T) {
	long := strings.Repeat("a", maxIDLength*2+1)
	for _, c := range []struct {
		p  QueryTracesParams
		ok bool
	}{
		{QueryTracesParams{SubAction: TraceGenAICalls, Service: "s", Agent: "atlhyper.investigate"}, true},
		{QueryTracesParams{SubAction: TraceGenAICalls, Service: "s", Entry: "POST /chat"}, true},
		{QueryTracesParams{SubAction: TraceGenAICalls, Service: "s", Agent: "a", Entry: "b"}, false},
		{QueryTracesParams{SubAction: TraceGenAICalls, Service: "s", Entry: long}, false},
		{QueryTracesParams{SubAction: TraceListServices, Agent: "a"}, false},
		{QueryTracesParams{SubAction: TraceGenAIUses, Entry: "b"}, false},
	} {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%+v：%v", c.p, err)
		}
	}
}

// 看得到正文、或按关键词数条数（能试出正文里有没有某个词）的都算读正文；只数条数的不算
func TestQueryLogsParams_ReadsBody(t *testing.T) {
	for _, c := range []struct {
		name string
		p    QueryLogsParams
		want bool
	}{
		{"列表", QueryLogsParams{}, true},
		{"按关键词的柱图", QueryLogsParams{SubAction: LogsHistogram, Query: "timeout"}, true},
		{"柱图", QueryLogsParams{SubAction: LogsHistogram, Level: "ERROR"}, false},
		{"按小时的条数", QueryLogsParams{SubAction: LogsHourStats}, false},
	} {
		if got := c.p.ReadsBody(); got != c.want {
			t.Errorf("%s：ReadsBody() = %v", c.name, got)
		}
	}
}
