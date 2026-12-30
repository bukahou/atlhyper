package tracesteps

import (
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// runMin 连着几步同一种才收成一行；maxRunTexts 缓存的几种操作最多写几个
const (
	runMin      = 2
	maxRunTexts = 3
)

type runKey struct {
	parent                     *step
	service                    serviceRef
	kind, target, text, detail string
}

// runsOf 同一层挨着的、同一种小调用：里面没有别的步、没出错。查库按语句的样子（只有值不同算同一种），读写缓存不分是哪一种操作
func runsOf(steps []*step) []model.TraceRun {
	out := []model.TraceRun{}
	for i := 0; i < len(steps); {
		n := 1
		if key, ok := runKeyOf(steps[i]); ok {
			for i+n < len(steps) {
				if next, ok := runKeyOf(steps[i+n]); !ok || next != key {
					break
				}
				n++
			}
		}
		if n >= runMin {
			out = append(out, runOf(steps[i:i+n]))
		}
		i += n
	}
	return out
}

func runKeyOf(s *step) (runKey, bool) {
	if len(s.inside) > 0 || s.failed() || s.parent == nil {
		return runKey{}, false
	}
	kind := kindOf(s)
	if kind == model.TraceStepInternal {
		return runKey{}, false
	}
	target, mark := targetOf(s.span, kind)
	k := runKey{parent: s.parent, service: refOf(s.span), kind: kind, target: target}
	if mark != cacheMark {
		k.text, _ = textOf(s.span)
		if s.span.DB != nil {
			k.detail = apm.StatementShape(s.span.DB.Statement)
		}
	}
	return k, true
}

// cacheMark 缓存的操作都很小、种类交错着来，分开写没有用
const cacheMark = "Rd"

func runOf(run []*step) model.TraceRun {
	first := run[0].outer()
	end := 0.0
	var texts []string
	for _, s := range run {
		end = max(end, s.outer().OffsetMs+s.outer().DurationMs)
		if text, _ := textOf(s.span); !slices.Contains(texts, text) && len(texts) < maxRunTexts {
			texts = append(texts, text)
		}
	}
	return model.TraceRun{First: run[0].span.SpanId, Count: len(run), Text: strings.Join(texts, " · "), ElapsedMs: round(end - first.OffsetMs)}
}
