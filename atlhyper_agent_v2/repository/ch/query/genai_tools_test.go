package query

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/column"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
)

// 每次调用各个工具的明细跟着原来那一条查询一起取，不另发查询：同一个聚合里收成（工具名、耗时、失败类别、结果字符数）
func TestBuildGenAICallsQuery_ToolUses(t *testing.T) {
	q, _ := buildGenAICallsQuery(repository.GenAIQueryOptions{Since: time.Hour})
	for _, want := range []string{
		"CAST(groupArrayIf(500)(tuple(if(tool = '', SpanName, tool), toInt64(Duration), if(StatusCode = 'Error', if(errType = '', '_OTHER', errType), ''), resultChars), op = 'execute_tool') AS " + toolUsesType + ") AS toolUses",
		"SpanAttributes['gen_ai.tool.name'] AS tool",
		"SpanAttributes['atlhyper.tool.result_chars'] AS resultChars",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("查询缺 %q：\n%s", want, q)
		}
	}
	if strings.Contains(q, "%!") {
		t.Errorf("占位没填满：%s", q)
	}
}

// ClickHouse 驱动给的元组数组 → 按工具合起来：耗时逐次留着，失败按类别数，没带结果字符数的不算进大小（不当成 0）
func TestToolUsesOf(t *testing.T) {
	col, err := column.Type(toolUsesType).Column("toolUses", &column.ServerContext{Timezone: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	ms := int64(time.Millisecond)
	if err := col.AppendRow([][]any{
		{"query_cluster", 120 * ms, "", "3000"}, {"query_logs", 40 * ms, "invalid_params", ""},
		{"query_cluster", 80 * ms, "", "1000"}, {"query_cluster", 5 * ms, "not_found", ""}, {"other_tool", 7 * ms, "", ""},
	}); err != nil {
		t.Fatal(err)
	}
	// 仓库层经 database/sql 读：驱动交出的值要能直接赋给 [][]any
	raw, ok := col.Row(0, false).([][]any)
	if !ok {
		t.Fatalf("驱动给的是 %T", col.Row(0, false))
	}
	got, err := toolUsesOf(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []apm.GenAIToolUse{
		{Name: "query_cluster", DurationsMs: []float64{120, 80, 5}, Errors: map[string]int{"not_found": 1}, ResultChars: 4000, Sized: 2},
		{Name: "query_logs", DurationsMs: []float64{40}, Errors: map[string]int{"invalid_params": 1}},
		{Name: "other_tool", DurationsMs: []float64{7}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v\n应为 %+v", got, want)
	}
	if none, err := toolUsesOf(nil); err != nil || none == nil || len(none) != 0 {
		t.Errorf("没调过工具：空列表（nil 是旧版 Agent 不带）：%v %v", none, err)
	}
	if _, err := toolUsesOf([][]any{{"a", "b"}}); err == nil {
		t.Error("形状不对要报错，不当成没调过")
	}
}
