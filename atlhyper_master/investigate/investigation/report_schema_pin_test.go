package investigation

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// 交报告工具（strict）的参数结构：现在的一份，与真调过的两份
const (
	submitReportSchemaFile = "testdata/submit_report_schema.json"
	// submitReportAcceptedFile 真模型收下过的最近一版（原因分成直接原因与根本原因）；submitReportRejectedFile 真模型以「编出的语法太大」拒掉的
	submitReportAcceptedFile = "testdata/submit_report_schema_accepted.json"
	submitReportRejectedFile = "testdata/submit_report_schema_rejected.json"
)

func readSchema(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSpace(raw)
}

// 交报告工具开 strict：厂商把参数结构编成语法，太大时整次调用被拒（compiled grammar is too large）。
// 语法多大只有真调说了算 ⇒ 结构逐字钉住：要改它，先看 TestReportTool_GrammarHeadroom 还剩多少，改了要真调一次（深度分析交得上报告）；
// 代码两栏这类成块的新内容走别的不开 strict 的工具
func TestReportTool_SchemaPinned(t *testing.T) {
	want := readSchema(t, submitReportSchemaFile)
	// 阳性对照：钉住的那份本身是一份像样的结构（空文件、坏文件不能让比对白白通过）
	var pinned struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(want, &pinned); err != nil || pinned.Properties["summary"] == nil || pinned.Properties["proposals"] == nil {
		t.Fatalf("%s 不是交报告的结构：%v", submitReportSchemaFile, err)
	}
	def := newReportTool(&reportBox{}, "", nil, reportCode{}, "query_logs").Definition()
	if !bytes.Equal(def.Parameters, want) {
		t.Errorf("交报告工具的参数结构变了（%d 字节，钉住的 %d 字节）：结构变了要真调验证，验过再更新 %s\n现在的：\n%s",
			len(def.Parameters), len(want), submitReportSchemaFile, def.Parameters)
	}
	for _, field := range []string{fieldCodeLocations, fieldCodeFixes, "codeOrigin", "rootCause", "confidence"} {
		if pinned.Properties[field] != nil {
			t.Errorf("交报告的参数里不该有 %s", field)
		}
	}
}

// grammarSize 一份参数结构里影响语法大小的几样（说明文字不进语法）：nodes 每个字段、对象、数组元素各算一个；
// optional 可不给的字段，union 「类型或 null」的字段（厂商文档点名这两样最贵，另有上限 24 与 16）
type grammarSize struct{ nodes, optional, union int }

func grammarSizeOf(t *testing.T, raw json.RawMessage) grammarSize {
	t.Helper()
	var size grammarSize
	var walk func(raw json.RawMessage)
	walk = func(raw json.RawMessage) {
		var node struct {
			Type       json.RawMessage            `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
			Items      json.RawMessage            `json:"items"`
		}
		if err := json.Unmarshal(raw, &node); err != nil {
			t.Fatal(err)
		}
		size.nodes++
		if bytes.HasPrefix(node.Type, []byte("[")) {
			size.union++
		}
		for name, p := range node.Properties {
			if !slices.Contains(node.Required, name) {
				size.optional++
			}
			walk(p)
		}
		if len(node.Items) > 0 {
			walk(node.Items)
		}
	}
	walk(raw)
	return size
}

// 交报告的参数结构离被拒的大小还有多远。上限没有公布，只知道在收下的与被拒的之间：
// 最贵的两样（可不给的、类型或 null）不超过收下过的那一版，字段个数停在两者之间靠收下的那一边（不过三分之一）
func TestReportTool_GrammarHeadroom(t *testing.T) {
	now := grammarSizeOf(t, newReportTool(&reportBox{}, "", nil, reportCode{}).Definition().Parameters)
	accepted, rejected := grammarSizeOf(t, readSchema(t, submitReportAcceptedFile)), grammarSizeOf(t, readSchema(t, submitReportRejectedFile))
	if want := (grammarSize{nodes: 50, optional: 14, union: 2}); accepted != want {
		t.Fatalf("收下过的那一版量出来是 %+v，要 %+v：量法或文件不对", accepted, want)
	}
	if want := (grammarSize{nodes: 64, optional: 17, union: 2}); rejected != want {
		t.Fatalf("被拒的那一版量出来是 %+v，要 %+v：量法或文件不对", rejected, want)
	}
	if now.optional > accepted.optional || now.union > accepted.union {
		t.Errorf("可不给的 %d 个、类型或 null 的 %d 个，比收下过的（%d、%d）多", now.optional, now.union, accepted.optional, accepted.union)
	}
	if limit := accepted.nodes + (rejected.nodes-accepted.nodes)/3; now.nodes > limit {
		t.Errorf("字段 %d 个，超过 %d（收下过的 %d，被拒的 %d）：先从别处减，或改走不开 strict 的工具", now.nodes, limit, accepted.nodes, rejected.nodes)
	}
	t.Logf("现在 %+v，收下过的 %+v，被拒的 %+v", now, accepted, rejected)
}
