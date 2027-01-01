// quick_look.go 交初步看法的工具：模型按结构交，服务端逐处检查；第一次不合格的退回去改，之后还不合格、能修的由后端修好收下
package investigation

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 初步看法的上限：列表的一格、事件页的一两行放得下
const (
	maxQuickLine  = 120 // 每一样最多几个字
	maxQuickBasis = 3   // 依据最多几条
)

// 初步看法的各栏（退回的每一处属于哪一栏）
const (
	sectionQuickLikely  = "likely"
	sectionQuickBasis   = "basis"
	sectionQuickMissing = "missing"
)

// quickLookBox 收下一次交的初步看法
type quickLookBox struct {
	mu    sync.Mutex
	tries int
	got   *model.QuickLookFindings
}

func (b *quickLookBox) take() *model.QuickLookFindings {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.got
}

// receive 收一次：第一次有不合格的逐处退回；之后再交的先修（mendQuickLook），修不了的才退回
func (b *quickLookBox) receive(f model.QuickLookFindings, internal internalWords) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tries++
	f = internal.named(f)
	err := checkQuickLook(f, internal.words)
	if err != nil && b.tries > 1 {
		f = mendQuickLook(f, internal.words)
		err = checkQuickLook(f, internal.words)
	}
	if err != nil {
		return err
	}
	b.got = &f
	return nil
}

// newQuickLookTool 只给这一次摘要用的工具；交成功的放进 box
func newQuickLookTool(box *quickLookBox, internal internalWords) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[model.QuickLookFindings]{
		Name:        prompts.QuickLookTool,
		Description: "交这起事件的初步看法。各字段的字数、条数上限写在字段说明里，超了会退回；用与提示词相同的语言写。",
		Permission:  toolkit.PermNone,
		Sensitivity: toolkit.S0Shape, // 方向是模型 → 服务端，不读数据
		Refine: func(s *jsonschema.Schema) {
			s.Properties["verdict"].Enum = []any{model.QuickLookLikely, model.QuickLookUnclear}
			for _, field := range []string{"likely", "missing"} {
				s.Properties[field].Description += fmt.Sprintf("（不超过 %d 字）", maxQuickLine)
			}
			basis := s.Properties["basis"]
			arrayOnly(basis)
			basis.Description += fmt.Sprintf("（最多 %d 条，每条不超过 %d 字）", maxQuickBasis, maxQuickLine)
		},
		Handler: func(_ context.Context, _ string, f model.QuickLookFindings) (string, error) {
			if err := box.receive(f, internal); err != nil {
				return "", err
			}
			return "初步看法已收到。", nil
		},
	})
}

// checkQuickLook 逐处检查：说得出的要有那一句、说不出的不许有，每样一句、不超过上限、不写内部叫法
func checkQuickLook(f model.QuickLookFindings, internal []string) error {
	l := &issueList{}
	line := func(section, field, v string) {
		if n := utf8.RuneCountInString(v); n > maxQuickLine {
			l.add(section, field, toolkit.IssueTooLong, fmt.Sprintf("超过 %d 字（有 %d 字）：请删到 %d 字以内再交", maxQuickLine, n, maxQuickLine*4/5), "")
		}
		for _, w := range toolkit.MentionedNames(v, internal) {
			l.add(section, field, toolkit.IssueInvalidValue, fmt.Sprintf("出现了内部的叫法 %s：读的人看不懂，写成是哪个对象、哪一种错误，或去掉", w), w)
		}
	}
	oneLine := func(section, field, v string) {
		line(section, field, v)
		if s := model.FirstSentence(v); utf8.RuneCountInString(s) < utf8.RuneCountInString(strings.TrimRight(strings.TrimSpace(v), "。")) {
			l.add(section, field, toolkit.IssueTooMany, "只写一句", "")
		}
	}
	switch likely := strings.TrimSpace(f.Likely); {
	case f.Verdict == model.QuickLookLikely && likely == "":
		l.add(sectionQuickLikely, "likely", toolkit.IssueEmpty, "verdict 是 likely 时要写最可能是什么；看不出就把 verdict 改成 unclear", "")
	case f.Verdict == model.QuickLookUnclear && likely != "":
		l.add(sectionQuickLikely, "likely", toolkit.IssueInvalidValue, "verdict 是 unclear 时这里交空串；看得出最可能是什么就把 verdict 改成 likely", "")
	}
	oneLine(sectionQuickLikely, "likely", f.Likely)
	if len(f.Basis) > maxQuickBasis {
		l.add(sectionQuickBasis, "basis", toolkit.IssueTooMany, fmt.Sprintf("最多 %d 条（有 %d 条），挑最说明问题的", maxQuickBasis, len(f.Basis)), "")
	}
	for i, b := range f.Basis {
		line(sectionQuickBasis, fmt.Sprintf("basis[%d]", i), b)
	}
	oneLine(sectionQuickMissing, "missing", f.Missing)
	return l.err()
}

// mendQuickLook 能修的修好：长的截在句子上，多的依据去掉，写着内部叫法的那一条去掉。
// 最可能的那一句里有内部叫法、或 verdict 与它对不上的不修（去掉就变了意思），留给检查退回
func mendQuickLook(f model.QuickLookFindings, internal []string) model.QuickLookFindings {
	plain := func(v string) bool { return len(toolkit.MentionedNames(v, internal)) == 0 }
	f.Likely = clipToSentence(model.FirstSentence(f.Likely), maxQuickLine)
	var basis []string
	for _, b := range f.Basis {
		if plain(b) && len(basis) < maxQuickBasis {
			basis = append(basis, clipToSentence(b, maxQuickLine))
		}
	}
	f.Basis = basis
	if !plain(f.Missing) {
		f.Missing = ""
	}
	f.Missing = clipToSentence(model.FirstSentence(f.Missing), maxQuickLine)
	return f
}

// 截断时能停的地方：一句完了，其次一句里的停顿
const (
	sentenceEnds = "。！？；"
	pauses       = "，、：,;:"
)

// clipToSentence v 超过 n 个字时截到最后一个完整的句子；一句就超了的截在停顿处，都没有时截在 n 个字上，后面接「…」
func clipToSentence(v string, n int) string {
	v = strings.TrimSpace(v)
	runes := []rune(v)
	if len(runes) <= n {
		return v
	}
	head := string(runes[:n-1])
	if i := strings.LastIndexAny(head, sentenceEnds); i > 0 {
		_, size := utf8.DecodeRuneInString(head[i:])
		return head[:i+size]
	}
	if i := strings.LastIndex(head, ". "); i > 0 {
		return head[:i+1]
	}
	if i := strings.LastIndexAny(head, pauses); i > len(head)/2 {
		return head[:i] + "…"
	}
	if i := strings.LastIndex(head, " "); i > len(head)/2 {
		return head[:i] + "…"
	}
	return head + "…"
}

// internalWords 这一次的材料里，读的人看不懂的内部叫法：实体键能换成「类型 名字」（keys），其余（错误指纹、事件编号）只能不写（words）
type internalWords struct {
	keys  []string
	words []string
}

// internalWordsOf 从证据里取；toolName 是交结果的工具自己的名字
func internalWordsOf(ev *incidentEvidence, toolName string) internalWords {
	w := internalWords{words: []string{toolName, ev.incident.ID}}
	for _, list := range [][]string{{ev.incident.Subject, ev.incident.RootCause}, entityKeysOf(ev)} {
		for _, key := range list {
			if key != "" && !slices.Contains(w.keys, key) {
				w.keys = append(w.keys, key)
			}
		}
	}
	slices.SortFunc(w.keys, func(a, b string) int { return len(b) - len(a) }) // 长的先换：短的可能是它的一段
	for _, list := range [][]string{fingerprintsOf(ev), incidentIDsOf(ev)} {
		w.words = append(w.words, list...)
	}
	return w
}

func entityKeysOf(ev *incidentEvidence) []string {
	keys := make([]string, 0, len(ev.entities))
	for _, m := range ev.entities {
		keys = append(keys, m.EntityKey)
	}
	return keys
}

func fingerprintsOf(ev *incidentEvidence) []string {
	var out []string
	if fp := conditionFingerprint(ev.conditionTarget); fp != "" {
		out = append(out, fp)
	}
	if ev.code != nil {
		for _, f := range ev.code.findings {
			out = append(out, f.fingerprint)
		}
	}
	return out
}

func incidentIDsOf(ev *incidentEvidence) []string {
	var out []string
	for _, inc := range slices.Concat(ev.historical, ev.concurrent, ev.coGroup) {
		out = append(out, inc.ID)
	}
	return out
}

// named 实体键换成「类型 名字」
func (w internalWords) named(f model.QuickLookFindings) model.QuickLookFindings {
	pairs := make([]string, 0, len(w.keys)*2)
	for _, key := range w.keys {
		if name := aiops.DescribeEntity(key); name != key {
			pairs = append(pairs, key, name)
		}
	}
	if len(pairs) == 0 {
		return f
	}
	r := strings.NewReplacer(pairs...)
	f.Likely, f.Missing = r.Replace(f.Likely), r.Replace(f.Missing)
	f.Basis = slices.Clone(f.Basis)
	for i := range f.Basis {
		f.Basis[i] = r.Replace(f.Basis[i])
	}
	return f
}
