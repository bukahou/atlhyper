package goldenfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiff(t *testing.T) {
	many := func(from, to int) string {
		var b strings.Builder
		for i := from; i < to; i++ {
			fmt.Fprintf(&b, "行 %d\n", i)
		}
		return b.String()
	}
	for _, c := range []struct {
		name, want, got string
		has             []string
	}{
		{"少一行", "a\nb\nc\n", "a\nc\n", []string{"- 第 2 行 b", "一共少了 1 行、多了 0 行"}},
		{"多一行", "a\nc\n", "a\nb\nc\n", []string{"+ 第 2 行 b", "一共少了 0 行、多了 1 行"}},
		{"改一行", "a\nb\nc\n", "a\nB\nc\n", []string{"- 第 2 行 b", "+ 第 2 行 B", "一共少了 1 行、多了 1 行"}},
		{"两处", "a\nb\nc\nd\n", "b\nc\nD\n", []string{"- 第 1 行 a", "- 第 4 行 d", "+ 第 3 行 D"}},
		{"最后多出来的", "a\n", "a\nb\n", []string{"+ 第 2 行 b"}},
		{"太多时只列前面的", many(0, 100), many(500, 900), []string{"……还有 476 行没有列出来", "一共少了 100 行、多了 400 行"}},
		{"一大段之后又对上", many(0, 2000), many(0, 100) + many(300, 2000), []string{"一共少了 200 行、多了 0 行"}},
	} {
		got := Diff(c.want, c.got)
		for _, part := range c.has {
			if !strings.Contains(got, part) {
				t.Errorf("%s：没有 %q\n%s", c.name, part, got)
			}
		}
	}
}

// failures 记下报了什么，不让测试真的失败
type failures struct {
	testing.TB
	said []string
}

func (f *failures) Helper() {}
func (f *failures) Errorf(format string, args ...any) {
	f.said = append(f.said, fmt.Sprintf(format, args...))
}

func TestCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "testdata", "one.golden")
	f := &failures{TB: t}
	Check(f, path, "a\nb", true, "go test . -update")
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "a\nb\n" {
		t.Fatalf("写出来的：%q，%v", raw, err)
	}
	if Check(f, path, "a\nb\n", false, "go test . -update"); len(f.said) != 0 {
		t.Errorf("一样的时候不该报：%v", f.said)
	}
	Check(f, path, "a\nc\n", false, "go test . -update")
	if len(f.said) != 1 || !strings.Contains(f.said[0], path) || !strings.Contains(f.said[0], "- 第 2 行 b") || !strings.Contains(f.said[0], "go test . -update") {
		t.Errorf("不一样时要写清哪一份、差在哪、怎么重写：%v", f.said)
	}
}

func TestText(t *testing.T) {
	source := "第一句。第二句；还有\n\n只有一句。\n没有句号"
	got := Text(source)
	if want := "| 第一句。\n  第二句；\n  还有\n| \n| 只有一句。\n| 没有句号\n"; got != want {
		t.Errorf("写成了：\n%s", got)
	}
	var back strings.Builder
	for i, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
		if strings.HasPrefix(line, "| ") && i > 0 {
			back.WriteString("\n")
		}
		back.WriteString(line[len("| "):])
	}
	if back.String() != source {
		t.Errorf("拼不回原样：%q", back.String())
	}
	if got := JSON([]byte(`{"b":1,"a":[2]}`)); got != "{\n  \"b\": 1,\n  \"a\": [\n    2\n  ]\n}\n" {
		t.Errorf("JSON 写成了：%s", got)
	}
}

func TestToolList(t *testing.T) {
	look := Tool{Name: "look", Description: "看。", Parameters: []byte(`{}`)}
	got := ToolList("1 级", []Tool{look, {Name: "ask", Description: "问", Note: "（strict）", Parameters: []byte(`{"type":"object"}`)}}, []Tool{look})
	want := "=== 1 级的工具，2 个 ===\nlook\nask\n\n--- 1 级的 ask ---\n| 问\n参数（strict）：\n{\n  \"type\": \"object\"\n}\n\n"
	if got != want {
		t.Errorf("写成了：\n%s", got)
	}
}
