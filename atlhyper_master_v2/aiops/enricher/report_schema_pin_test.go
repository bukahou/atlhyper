package enricher

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

// submitReportSchemaFile 交报告工具（strict）的参数结构：在真模型上验过的那一版
const submitReportSchemaFile = "testdata/submit_report_schema.json"

// 交报告工具开 strict：厂商把参数结构编成语法，太大时整次调用被拒（compiled grammar is too large）。
// 语法多大按字段、分支数估不准，只有真调说了算 ⇒ 结构钉在真模型上验过的那一版，逐字相同。
// 要改交报告的参数结构：先真调验证（深度分析交得上报告），验过再更新这份文件；代码两栏这类新内容走别的不开 strict 的工具
func TestReportTool_SchemaPinned(t *testing.T) {
	want, err := os.ReadFile(submitReportSchemaFile)
	if err != nil {
		t.Fatal(err)
	}
	want = bytes.TrimSpace(want)
	// 阳性对照：钉住的那份本身是一份像样的结构（空文件、坏文件不能让比对白白通过）
	var pinned struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(want, &pinned); err != nil || pinned.Properties["summary"] == nil || pinned.Properties["proposals"] == nil {
		t.Fatalf("%s 不是交报告的结构：%v", submitReportSchemaFile, err)
	}
	def := newReportTool(&reportBox{}, "", nil, reportCode{}, "query_logs").Definition()
	if !bytes.Equal(def.Parameters, want) {
		t.Errorf("交报告工具的参数结构与真模型上验过的那一版不同（%d 字节，验过的 %d 字节）：改它要先真调验证，验过再更新 %s\n现在的：\n%s",
			len(def.Parameters), len(want), submitReportSchemaFile, def.Parameters)
	}
	for _, field := range []string{fieldCodeLocations, fieldCodeFixes, "codeOrigin"} {
		if pinned.Properties[field] != nil {
			t.Errorf("验过的那一版里没有 %s", field)
		}
	}
}
