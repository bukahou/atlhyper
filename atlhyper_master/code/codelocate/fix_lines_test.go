package codelocate

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/shared/model"
)

const fixFile = `package shop

func itemAt(items []string, n int) string {
	return items[n]
}

func total(orders []Order) int {
	sum := 0
	for _, o := range orders {
		sum += o.Price
	}
	return sum
}
`

// fixHost 只会读一个文件
type fixHost struct {
	codehost.CodeHost
	content string
	err     error
}

func (h fixHost) ReadFile(context.Context, string, string, string) (*codehost.File, error) {
	if h.err != nil {
		return nil, h.err
	}
	return &codehost.File{Content: h.content}, nil
}

type fixVisibility bool

func (v fixVisibility) Private(context.Context, string) (bool, error) { return bool(v), nil }

func renderFix(lines []model.CodeFixLine) string {
	sign := map[string]string{model.CodeFixSame: " ", model.CodeFixDel: "-", model.CodeFixAdd: "+"}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = itoa(l.Line) + sign[l.Op] + l.Text
	}
	return strings.Join(out, "\n")
}

func TestFixLines(t *testing.T) {
	fix := func(from, to int, suggestion string) model.InvestigationCodeFix {
		return model.InvestigationCodeFix{Key: "k", Repo: "example-org/example-repo", Path: "shop/items.go", StartLine: from, EndLine: to, Title: "改", Rationale: "因为", Suggestion: suggestion, Revision: strings.Repeat("a", 40)}
	}
	for _, c := range []struct {
		name   string
		host   codehost.CodeHost
		fix    model.InvestigationCodeFix
		noDiff string
		want   string
	}{
		{"只改一行：没有一行原样留下，也认得出是同一段；补上缩进", fixHost{content: fixFile}, fix(4, 4, "return items[n-1]"), "",
			"2 \n3 func itemAt(items []string, n int) string {\n4-\treturn items[n]\n4+\treturn items[n-1]\n5 }\n6 "},
		{"多行里只换中间一行，其余原样", fixHost{content: fixFile}, fix(9, 11, "\tfor _, o := range orders {\n\t\tsum += o.Price * o.Count\n\t}"), "",
			"7 func total(orders []Order) int {\n8 \tsum := 0\n9 \tfor _, o := range orders {\n10-\t\tsum += o.Price\n10+\t\tsum += o.Price * o.Count\n11 \t}\n12 \treturn sum\n13 }"},
		{"写的是另一段代码", fixHost{content: fixFile}, fix(4, 4, "connectDatabase(ctx, retry)"), model.CodeFixNotAligned, ""},
		{"与原文一样", fixHost{content: fixFile}, fix(4, 4, "\treturn items[n]"), model.CodeFixNotAligned, ""},
		{"没有写法", fixHost{content: fixFile}, fix(4, 4, ""), model.CodeFixNoSuggestion, ""},
		{"读不到", fixHost{err: codehost.ErrNotFound}, fix(4, 4, "return items[n-1]"), model.CodeFixUnreadable, ""},
		{"行号超出文件", fixHost{content: fixFile}, fix(12, 60, "return sum"), model.CodeFixUnreadable, ""},
		{"没连代码托管", nil, fix(4, 4, "return items[n-1]"), model.CodeFixUnreadable, ""},
		{"建议只写了一小截：不当成要删掉其余几十行", fixHost{content: strings.Repeat("\tstep()\n", 40) + "\treturn nil\n"}, fix(1, 41, "return err"), model.CodeFixNotAligned, ""},
	} {
		l := NewCodeLocator(Deps{Code: c.host, Visibility: fixVisibility(false)})
		got := l.FixLines(context.Background(), []model.InvestigationCodeFix{c.fix})
		if len(got.Items) != 1 || got.Items[0].NoDiff != c.noDiff || renderFix(got.Items[0].Lines) != c.want {
			t.Errorf("%s：原因 %q\n%s\n要 %q\n%s", c.name, got.Items[0].NoDiff, renderFix(got.Items[0].Lines), c.noDiff, c.want)
		}
		if got.Items[0].Title != "改" || got.Items[0].Lines == nil {
			t.Errorf("%s：建议本身照给：%+v", c.name, got.Items[0])
		}
		if len(got.PrivateReads) != 0 {
			t.Errorf("%s：公开仓库不记审计：%v", c.name, got.PrivateReads)
		}
	}
	private := NewCodeLocator(Deps{Code: fixHost{content: fixFile}, Visibility: fixVisibility(true)}).FixLines(context.Background(), []model.InvestigationCodeFix{fix(4, 4, "return items[n-1]")})
	if reads := private.PrivateReads["example-org/example-repo"]; len(reads) != 1 || reads[0] != strings.Repeat("a", 40)+":shop/items.go#L2-L6" {
		t.Errorf("读了私有仓库的哪几行：%v", private.PrivateReads)
	}
}
