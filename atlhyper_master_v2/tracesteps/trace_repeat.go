package tracesteps

import (
	"math"
	"regexp"
	"strings"

	"AtlHyper/model_v3/apm"
)

// repeatMin 连着重复几段才合成一行
const repeatMin = 3

// SpanRun 瀑布图里连着重复的同一种操作（如循环里一次次查同一张表）
type SpanRun struct {
	FirstSpanID string  `json:"firstSpanId"`
	Count       int     `json:"count"`     // 从第一段起连着的几段（按 LayoutSpans 排好的顺序）
	OffsetMs    float64 `json:"offsetMs"`  // 第一段的开始
	ElapsedMs   float64 `json:"elapsedMs"` // 从第一段开始到最后结束的那段结束
	SlowestMs   float64 `json:"slowestMs"`
}

// RepeatedRuns 找出 LayoutSpans 排好的段里连着重复的：同一个上级、同一个服务、同一种操作、语句只有值不同；
// 带下级的、出错的不合（合起来就看不到了）
func RepeatedRuns(spans []apm.Span) []SpanRun {
	out := []SpanRun{}
	for i := 0; i < len(spans); {
		n := 1
		if key, ok := repeatKeyOf(spans, i); ok {
			for i+n < len(spans) {
				if next, ok := repeatKeyOf(spans, i+n); !ok || next != key {
					break
				}
				n++
			}
		}
		if n >= repeatMin {
			out = append(out, spanRunOf(spans[i:i+n]))
		}
		i += n
	}
	return out
}

type repeatKey struct{ parent, service, kind, operation, statement string }

func repeatKeyOf(spans []apm.Span, i int) (repeatKey, bool) {
	s := spans[i]
	hasChild := i+1 < len(spans) && spans[i+1].Depth > s.Depth
	if hasChild || s.IsError() || s.ParentSpanId == "" {
		return repeatKey{}, false
	}
	k := repeatKey{parent: s.ParentSpanId, service: s.ServiceName, kind: s.SpanKind, operation: s.Operation}
	if s.DB != nil {
		k.statement = StatementShape(s.DB.Statement)
	}
	return k, true
}

func spanRunOf(run []apm.Span) SpanRun {
	first := run[0]
	end, slowest := 0.0, 0.0
	for _, s := range run {
		end = math.Max(end, s.OffsetMs+s.DurationMs)
		slowest = math.Max(slowest, s.DurationMs)
	}
	return SpanRun{FirstSpanID: first.SpanId, Count: len(run), OffsetMs: first.OffsetMs, ElapsedMs: math.Round((end-first.OffsetMs)*100) / 100, SlowestMs: slowest}
}

var (
	statementValue = regexp.MustCompile(`'(?:[^']|'')*'|\$\d+|\b\d+(?:\.\d+)?\b`)
	statementList  = regexp.MustCompile(`\?(?:\s*,\s*\?)+`)
)

// StatementShape 语句去掉值之后的样子，只用来比两段是不是同一种查询
func StatementShape(statement string) string {
	shape := statementValue.ReplaceAllString(statement, "?")
	shape = statementList.ReplaceAllString(shape, "?")
	return strings.Join(strings.Fields(shape), " ")
}
