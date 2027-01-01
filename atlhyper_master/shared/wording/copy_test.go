package wording

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// leaves 一份文案的全部字：路径 → 字
func leaves(c *Copy) map[string]string {
	out := map[string]string{}
	var walk func(path string, v reflect.Value)
	walk = func(path string, v reflect.Value) {
		switch v.Kind() {
		case reflect.String:
			out[path] = v.String()
		case reflect.Struct:
			for i := range v.NumField() {
				walk(path+"."+v.Type().Field(i).Name, v.Field(i))
			}
		case reflect.Map:
			for _, k := range v.MapKeys() {
				walk(path+"."+k.String(), v.MapIndex(k))
			}
		}
	}
	walk("", reflect.ValueOf(*c))
	delete(out, ".Language")
	return out
}

func placeholders(s string) []string {
	var out []string
	for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return out
}

// 三种语言同样的键、同样的占位，一条都不空
func TestCopy_SameKeysAndPlaceholders(t *testing.T) {
	base := leaves(Of(Chinese))
	if len(base) < 200 {
		t.Fatalf("只读到 %d 条，读法不对", len(base))
	}
	for _, lang := range Languages() {
		own := leaves(Of(lang))
		if Of(lang).Language != lang {
			t.Errorf("%s 的文案标成了 %s", lang, Of(lang).Language)
		}
		for path, zh := range base {
			text, ok := own[path]
			if !ok || text == "" {
				t.Errorf("%s 缺 %s（中文「%s」）", lang, path, zh)
				continue
			}
			if got, want := placeholders(text), placeholders(zh); !slices.Equal(got, want) {
				t.Errorf("%s %s 的占位 %v，中文是 %v", lang, path, got, want)
			}
		}
		for path := range own {
			if _, ok := base[path]; !ok {
				t.Errorf("%s 多出 %s", lang, path)
			}
		}
	}
}

// 英文里没有漏翻的中文、中文标点与直的引号
func TestCopy_EnglishHasNoCJK(t *testing.T) {
	odd := regexp.MustCompile(`[，。：；、「」（）'"]`)
	for path, text := range leaves(Of(English)) {
		if strings.ContainsFunc(text, func(r rune) bool { return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) }) || odd.MatchString(text) {
			t.Errorf("%s：%s", path, text)
		}
	}
}

func TestFill(t *testing.T) {
	for _, c := range []struct {
		template string
		args     []any
		want     string
	}{
		{"{n} {n|Pod|Pods}", []any{"n", 1}, "1 Pod"},
		{"{n} {n|Pod|Pods}", []any{"n", 0}, "0 Pods"},
		{"{n} {n|Pod|Pods}", []any{"n", "1.2"}, "1.2 Pods"},
		{"{a} {b}", []any{"a", "{b}", "b", "x"}, "{b} x"}, // 填进去的值不再当模板
		{"{missing}", nil, "{missing}"},
	} {
		if got := Fill(c.template, c.args...); got != c.want {
			t.Errorf("Fill(%q, %v) = %q，应为 %q", c.template, c.args, got, c.want)
		}
	}
}

func TestLanguages(t *testing.T) {
	if got := fmt.Sprint(Languages()); got != "[zh ja en]" {
		t.Errorf("能用的语言 %s", got)
	}
	if _, ok := Parse("fr"); ok {
		t.Error("认不出的语言当成了能用的")
	}
	if Of("fr") != Of(Default) {
		t.Error("认不出的语言没有按默认语言写")
	}
}

// term 页面词表（atlhyper_web/src/i18n/glossary.ts）的一条
type term struct {
	zh, en              string
	also, except, avoid []string
	strict              bool
}

func glossary(t *testing.T) []term {
	t.Helper()
	raw, err := os.ReadFile("../../../atlhyper_web/src/i18n/glossary.ts")
	if err != nil {
		t.Fatal(err)
	}
	quoted := regexp.MustCompile(`"([^"]*)"`)
	list := func(line, key string) []string {
		m := regexp.MustCompile(key + `: \[([^\]]*)\]`).FindStringSubmatch(line)
		if m == nil {
			return nil
		}
		var out []string
		for _, q := range quoted.FindAllStringSubmatch(m[1], -1) {
			out = append(out, strings.ToLower(q[1]))
		}
		return out
	}
	entry := regexp.MustCompile(`^\s*\{ zh: "([^"]*)", en: "([^"]*)"`)
	var terms []term
	for line := range strings.Lines(string(raw)) {
		if m := entry.FindStringSubmatch(line); m != nil {
			terms = append(terms, term{zh: m[1], en: strings.ToLower(m[2]), also: list(line, "also"), except: list(line, "except"), avoid: list(line, "avoid"),
				strict: strings.Contains(line, "strict: true")})
		}
	}
	if len(terms) < 60 {
		t.Fatalf("词表只读到 %d 条", len(terms))
	}
	return terms
}

// 英文与页面的词表同一种叫法：中文里有这个词，英文里就是这个译法；不出现词表里不用的那种叫法
func TestCopy_FollowsPageGlossary(t *testing.T) {
	zh, en := leaves(Of(Chinese)), leaves(Of(English))
	for _, x := range glossary(t) {
		for path, text := range en {
			lower := strings.ToLower(placeholder.ReplaceAllString(text, "$2 $3")) // 占位的名字不算字
			for _, bad := range x.avoid {
				if regexp.MustCompile(`\b` + regexp.QuoteMeta(bad) + `\b`).MatchString(lower) {
					t.Errorf("%s 用了「%s」（%s 写 %s）：%s", path, bad, x.zh, x.en, text)
				}
			}
			source := zh[path]
			for _, longer := range x.except {
				source = strings.ReplaceAll(source, longer, "")
			}
			if !x.strict || !strings.Contains(source, x.zh) {
				continue
			}
			if !slices.ContainsFunc(append([]string{x.en}, x.also...), func(want string) bool { return strings.Contains(lower, want) }) {
				t.Errorf("%s：「%s」应写 %s：%s", path, x.zh, x.en, text)
			}
		}
	}
}
