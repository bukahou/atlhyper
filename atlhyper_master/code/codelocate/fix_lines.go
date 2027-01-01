package codelocate

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/shared/model"
)

const (
	fixContext     = 2  // 前后各带几行原文
	fixReadBudget  = 10 // 一次最多调几次代码托管（文件大多已在缓存里）
	fixMinSimilar  = 0.3
	fixMaxLoneDels = 10 // 去掉却没有对应写法的行多过这么多、又多过建议的两倍：建议没写全，不当成要删这么多
)

// FixRead 代码修改建议对着原文写出的改动；PrivateReads 读了哪些私有仓库的哪几行（仓库 → 「提交:路径#行」，记审计用）
type FixRead struct {
	Items        []model.CodeFixView
	PrivateReads map[string][]string
}

// FixLines 每条建议按它那个提交的原文写成「− / +」；读不到、对不上的写明原因，不影响别的几条
func (l *Locator) FixLines(ctx context.Context, fixes []model.InvestigationCodeFix) FixRead {
	ctx = codehost.WithCallBudget(ctx, fixReadBudget)
	out := FixRead{Items: make([]model.CodeFixView, 0, len(fixes)), PrivateReads: map[string][]string{}}
	for _, f := range fixes {
		v := model.CodeFixView{InvestigationCodeFix: f, Lines: []model.CodeFixLine{}}
		switch {
		case strings.TrimSpace(f.Suggestion) == "":
			v.NoDiff = model.CodeFixNoSuggestion
		case l.d.Code == nil || !codehost.FullSHA(f.Revision):
			v.NoDiff = model.CodeFixUnreadable
		default:
			from := max(1, f.StartLine-fixContext)
			got, err := ReadRepoLines(ctx, l.d.Code, f.Repo, f.Revision, f.Path, from, f.EndLine+fixContext)
			if err != nil || got.Withheld != "" || got.Clipped || got.To < f.EndLine {
				v.NoDiff = model.CodeFixUnreadable
				break
			}
			if lines, ok := diffFix(got.Lines, got.From, f); ok {
				v.Lines = lines
				// 私有仓库的原文交出去要记审计；判断不了是不是私有时按私有记
				if private, err := l.isPrivate(ctx, f.Repo); err != nil || private {
					out.PrivateReads[f.Repo] = append(out.PrivateReads[f.Repo], fmt.Sprintf("%s:%s#L%d-L%d", f.Revision, got.Path, got.From, got.To))
				}
			} else {
				v.NoDiff = model.CodeFixNotAligned
			}
		}
		out.Items = append(out.Items, v)
	}
	return out
}

func (l *Locator) isPrivate(ctx context.Context, repo string) (bool, error) {
	if l.d.Visibility == nil {
		return true, nil
	}
	return l.d.Visibility.Private(ctx, repo)
}

// diffFix source 从第 from 行起、含前后文的原文；建议替换其中 StartLine–EndLine 那几行。对不上时 ok 为假
func diffFix(source []string, from int, f model.InvestigationCodeFix) ([]model.CodeFixLine, bool) {
	head, tail := source[:f.StartLine-from], source[f.EndLine-from+1:]
	old := source[f.StartLine-from : f.EndLine-from+1]
	next := reindent(strings.Split(strings.Trim(strings.ReplaceAll(f.Suggestion, "\r\n", "\n"), "\n"), "\n"), old)
	pairs := commonLines(old, next)
	if len(pairs) == 0 && similarity(old, next) < fixMinSimilar {
		return nil, false
	}
	dels, adds := len(old)-len(pairs), len(next)-len(pairs)
	if dels == 0 && adds == 0 || dels-adds > fixMaxLoneDels && dels > 2*len(next) {
		return nil, false
	}
	out := make([]model.CodeFixLine, 0, len(source)+adds)
	add := func(op string, line int, text string) {
		out = append(out, model.CodeFixLine{Op: op, Line: line, Text: text})
	}
	for i, s := range head {
		add(model.CodeFixSame, from+i, s)
	}
	i, j := 0, 0
	flush := func(oldTo, nextTo int) {
		for ; i < oldTo; i++ {
			add(model.CodeFixDel, f.StartLine+i, old[i])
		}
		for ; j < nextTo; j++ {
			add(model.CodeFixAdd, f.StartLine+j, next[j])
		}
	}
	for _, p := range pairs {
		flush(p[0], p[1])
		add(model.CodeFixSame, f.StartLine+i, old[i])
		i, j = i+1, j+1
	}
	flush(len(old), len(next))
	for k, s := range tail {
		add(model.CodeFixSame, f.EndLine+1+k, s)
	}
	return out, true
}

// commonLines 两段里按先后都有的行（最长公共子序列；只看去掉首尾空白之后一不一样）：[旧的第几行, 新的第几行]
func commonLines(old, next []string) [][2]int {
	best := make([][]int, len(old)+1)
	for i := range best {
		best[i] = make([]int, len(next)+1)
	}
	same := func(i, j int) bool { return strings.TrimSpace(old[i]) == strings.TrimSpace(next[j]) }
	for i := len(old) - 1; i >= 0; i-- {
		for j := len(next) - 1; j >= 0; j-- {
			if same(i, j) {
				best[i][j] = best[i+1][j+1] + 1
			} else {
				best[i][j] = max(best[i+1][j], best[i][j+1])
			}
		}
	}
	var out [][2]int
	for i, j := 0, 0; i < len(old) && j < len(next); {
		switch {
		case same(i, j):
			if strings.TrimSpace(old[i]) != "" || len(out) > 0 { // 只有空行一样不算对得上
				out = append(out, [2]int{i, j})
			}
			i, j = i+1, j+1
		case best[i+1][j] >= best[i][j+1]:
			i++
		default:
			j++
		}
	}
	return out
}

var fixToken = regexp.MustCompile(`[\p{L}\p{N}_]+`)

// similarity 两段用到的词有多少一样（0–1）：只改了一两行、没有一行原样留下时，靠它判断是不是同一段
func similarity(a, b []string) float64 {
	count := map[string]int{}
	total := 0
	for _, w := range fixToken.FindAllString(strings.Join(a, "\n"), -1) {
		count[w]++
		total++
	}
	shared := 0
	for _, w := range fixToken.FindAllString(strings.Join(b, "\n"), -1) {
		total++
		if count[w] > 0 {
			count[w]--
			shared++
		}
	}
	if total == 0 {
		return 0
	}
	return 2 * float64(shared) / float64(total)
}

// reindent 建议的写法没带原文那一层缩进时补上（只补整段共同少的那一截）
func reindent(next, old []string) []string {
	want, got := commonIndent(old), commonIndent(next)
	if got != "" || want == "" {
		return next
	}
	out := make([]string, len(next))
	for i, s := range next {
		if strings.TrimSpace(s) != "" {
			s = want + s
		}
		out[i] = s
	}
	return out
}

func commonIndent(lines []string) string {
	indent, seen := "", false
	for _, s := range lines {
		if strings.TrimSpace(s) == "" {
			continue
		}
		lead := s[:len(s)-len(strings.TrimLeft(s, " \t"))]
		if !seen {
			indent, seen = lead, true
			continue
		}
		for !strings.HasPrefix(lead, indent) {
			indent = indent[:len(indent)-1]
		}
	}
	return indent
}
