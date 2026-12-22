package toolkit

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

type locateItem struct {
	Name string `json:"name"`
	Line int    `json:"line"`
	Role string `json:"role"`
	Note string `json:"note,omitempty"`
}

type locateParams struct {
	Items []locateItem `json:"items"`
	Other []locateItem `json:"other"`
}

func locateTool(t *testing.T, withSections bool) *Tool {
	t.Helper()
	spec := Spec[locateParams]{
		Name: "submit_parts", Description: "d", Permission: PermNone, Sensitivity: S0Shape,
		Refine: func(s *jsonschema.Schema) {
			for _, f := range []string{"items", "other"} {
				s.Properties[f].Types, s.Properties[f].Type = nil, "array"
				s.Properties[f].Items.Properties["role"].Enum = []any{"a", "b"}
			}
		},
		Handler: func(context.Context, string, locateParams) (string, error) { return "ok", nil },
	}
	if withSections {
		spec.SectionOf = func(field string) string { return "sec-" + field }
	}
	tool, err := Define(spec)
	if err != nil {
		t.Fatal(err)
	}
	return tool
}

const locateGoodItem = `{"name": "n", "line": 3, "role": "a"}`

// schema 没过时按位置逐处退回：栏按顶层字段定，位置写到下标与字段；说明按结构写、不带交上来的正文
func TestSectionOf_LocatesSchemaIssues(t *testing.T) {
	tool := locateTool(t, true)
	for name, c := range map[string]struct {
		raw, field, section, detail, value string
	}{
		"元素写成了字符串": {`{"items": ["name n line 3 role a"], "other": []}`, "items[0]", "sec-items", "要是 object，交的是 string", ""},
		"整栏写成了字符串": {`{"items": "[` + strings.ReplaceAll(locateGoodItem, `"`, `'`) + `]", "other": []}`, "items", "sec-items", "要是 array，交的是 string", ""},
		"整栏是 null": {`{"items": [], "other": null}`, "other", "sec-other", "要是 array，交的是 null", ""},
		"缺了元素里的必填": {`{"items": [{"line": 3, "role": "a"}], "other": []}`, "items[0].name", "sec-items", "缺这一项（必填）", ""},
		"缺了一整栏":    {`{"items": []}`, "other", "sec-other", "缺这一项（必填）", ""},
		"类型不对":     {`{"items": [], "other": [` + locateGoodItem + `, {"name": "n", "line": "3", "role": "a"}]}`, "other[1].line", "sec-other", "要是 integer，交的是 string", ""},
		"小数写进了整数":  {`{"items": [{"name": "n", "line": 3.5, "role": "a"}], "other": []}`, "items[0].line", "sec-items", "要是 integer，交的是 number", ""},
		"枚举外的值":    {`{"items": [{"name": "n", "line": 3, "role": "zz"}], "other": []}`, "items[0].role", "sec-items", "要是 a / b 之一", "zz"},
		"不认识的字段":   {`{"items": [{"name": "n", "line": 3, "role": "a", "url": "x"}], "other": []}`, "items[0].url", "sec-items", "不认识这一项", "url"},
		"不认识的顶层字段": {`{"items": [], "other": [], "extra": 1}`, "extra", "sec-extra", "不认识这一项", "extra"},
	} {
		_, err := tool.Call(context.Background(), "c1", func(string) bool { return true }, []byte(c.raw))
		issues := Issues(err)
		if !errors.Is(err, ErrInvalidParams) || len(issues) != 1 {
			t.Errorf("%s：应退回一处，得到 %+v（%v）", name, issues, err)
			continue
		}
		is := issues[0]
		if is.Field != c.field || is.Section != c.section || is.Category != IssueSchema || !strings.Contains(is.Detail, c.detail) || is.Value != c.value {
			t.Errorf("%s：%+v", name, is)
		}
		if strings.Contains(is.Detail, "name n line") {
			t.Errorf("%s：说明里带了交上来的正文：%q", name, is.Detail)
		}
	}
	// 几处同时不合格：一次全列出来
	_, err := tool.Call(context.Background(), "c1", func(string) bool { return true }, []byte(`{"items": ["x", `+locateGoodItem+`, {"name": 1, "line": 3, "role": "a"}], "other": null}`))
	var fields []string
	for _, is := range Issues(err) {
		fields = append(fields, is.Field)
	}
	if strings.Join(fields, ",") != "items[0],items[2].name,other" {
		t.Errorf("各处：%v", fields)
	}
	// 阳性对照：合格的照收
	if out, err := tool.Call(context.Background(), "c1", func(string) bool { return true }, []byte(`{"items": [`+locateGoodItem+`], "other": []}`)); err != nil || out != "ok" {
		t.Errorf("合格的被退回：%v", err)
	}
}

// 不设 SectionOf 的工具照旧：schema 没过整个算一处，说明是校验的原文
func TestSectionOf_UnsetKeepsWholeIssue(t *testing.T) {
	_, err := locateTool(t, false).Call(context.Background(), "c1", func(string) bool { return true }, []byte(`{"items": ["x"], "other": []}`))
	issues := Issues(err)
	if len(issues) != 1 || issues[0].Field != "" || issues[0].Section != "" || issues[0].Category != IssueSchema {
		t.Errorf("%+v", issues)
	}
}
