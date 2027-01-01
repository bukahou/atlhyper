package genai

import (
	"errors"
	"math"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// ErrCallNotFound 这条链路里这个服务没有问过模型
var ErrCallNotFound = errors.New("没有这次大模型调用")

const (
	// maxSteps 一次调用最多画几步
	maxSteps = 200
	// usualBasis 「平时」取同一用途最近几次
	usualBasis = 30
)

func isInference(op string) bool { return slices.Contains(apm.GenAIInferenceOps, op) }

func stepKind(op string) string {
	switch {
	case op == apm.GenAIOpInvokeAgent:
		return model.GenAIStepAgent
	case isInference(op):
		return model.GenAIStepChat
	case op == apm.GenAIOpExecuteTool:
		return model.GenAIStepTool
	}
	return model.GenAIStepCall
}

// callFacts 一次调用的段算出来的事实（BuildCall 与 BuildContent 共用同一个轮次编号）
type callFacts struct {
	spans   []apm.GenAISpan // 按开始时间
	start   time.Time
	totalMs float64
	rounds  map[string]int // 问模型的段 → 第几轮
	use     model.GenAIUse
}

func factsOf(cs *apm.GenAICallSpans) (*callFacts, error) {
	if cs == nil || len(cs.Spans) == 0 {
		return nil, ErrCallNotFound
	}
	spans := append([]apm.GenAISpan(nil), cs.Spans...)
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].StartedAt.Before(spans[j].StartedAt) })
	f := &callFacts{spans: spans, start: spans[0].StartedAt, rounds: map[string]int{}}
	end := f.start
	agent := ""
	for _, s := range spans {
		if e := s.StartedAt.Add(time.Duration(s.DurationMs * float64(time.Millisecond))); e.After(end) {
			end = e
		}
		if isInference(s.Operation) {
			f.rounds[s.SpanID] = len(f.rounds) + 1
		}
		if s.Operation == apm.GenAIOpInvokeAgent && agent == "" {
			agent = s.Agent
		}
	}
	if len(f.rounds) == 0 {
		return nil, ErrCallNotFound
	}
	f.totalMs = float64(end.Sub(f.start)) / float64(time.Millisecond)
	f.use = useOf(cs.Service, cs.Namespace, cs.Environment, agent, spans[0].Name)
	return f, nil
}

// BuildCall 一次调用的每一步、每一轮的 token、最长的一轮、与平时比。history 是同一服务最近的调用（用来算平时，不含这一次）
func BuildCall(cs *apm.GenAICallSpans, spanID string, history []apm.GenAICallRow) (*model.GenAICall, error) {
	f, err := factsOf(cs)
	if err != nil {
		return nil, err
	}
	out := &model.GenAICall{
		TraceID: cs.TraceID, SpanID: spanID, Use: f.use, StartedAt: f.start.UTC().Format(time.RFC3339Nano),
		DurationMs: math.Round(f.totalMs), Steps: []model.GenAIStep{}, PerRound: []model.GenAIRoundTokens{},
		Models: []string{}, ContentCaptured: cs.ContentCaptured,
	}
	ids := map[string]bool{}
	for _, s := range f.spans {
		ids[s.SpanID] = true
	}
	parent := map[string]string{}
	for _, s := range f.spans {
		parent[s.SpanID] = s.ParentSpanID
	}
	depthOf := func(id string) int {
		d := 0
		for p := parent[id]; ids[p] && d < 32; p = parent[p] {
			d++
		}
		return d
	}
	models := map[string]bool{}
	var errorTypes, finishes []string
	// 整次的结果（apm.CallFailed）：有 invoke_agent 段时看它，没有时看最后一轮问模型
	agents, agentsFailed, lastChatFailed := 0, 0, false
	var lastChatAt time.Time
	var waiting []interval
	for _, s := range f.spans {
		if s.IncidentID != "" && out.IncidentID == "" {
			out.IncidentID = s.IncidentID
		}
		kind := stepKind(s.Operation)
		step := model.GenAIStep{
			SpanID: s.SpanID, Depth: depthOf(s.SpanID), Kind: kind, Name: s.Name, DurationMs: math.Round(s.DurationMs*10) / 10,
			Model: s.Model, Failed: s.Failed,
		}
		if f.totalMs > 0 {
			step.StartPct = round1(float64(s.StartedAt.Sub(f.start)) / float64(time.Millisecond) / f.totalMs * 100)
			step.WidthPct = round1(s.DurationMs / f.totalMs * 100)
		}
		switch kind {
		case model.GenAIStepChat:
			step.Round = f.rounds[s.SpanID]
			t := tokenSum(s.Tokens)
			step.Tokens = &t
			step.FirstTokenMs = s.FirstChunkMs
			if len(s.FinishReasons) > 0 {
				step.FinishReason = s.FinishReasons[0]
			}
			out.Rounds++
			waiting = append(waiting, interval{s.StartedAt, s.StartedAt.Add(time.Duration(s.DurationMs * float64(time.Millisecond)))})
			addTokens(&out.Tokens, s.Tokens)
			out.PerRound = append(out.PerRound, model.GenAIRoundTokens{Round: step.Round, Tokens: s.Tokens.Total(), CacheRead: s.Tokens.CacheRead})
			if s.Model != "" {
				models[s.Model] = true
			}
			finishes = append(finishes, s.FinishReasons...)
			if out.LongestRound == nil || step.DurationMs > out.LongestRound.DurationMs {
				longest := step
				out.LongestRound = &longest
			}
			if !s.StartedAt.Before(lastChatAt) {
				lastChatAt, lastChatFailed = s.StartedAt, s.Failed
			}
		case model.GenAIStepTool:
			out.Tools++
			if s.ToolName != "" {
				step.Name = s.ToolName
			}
		case model.GenAIStepAgent:
			step.Name = s.Agent
			agents++
			if s.Failed {
				agentsFailed++
			}
		}
		if s.Failed && s.Operation != "" {
			step.ErrorType = s.ErrorType
			if reasons := callReasons(true, nonEmpty(s.ErrorType), nil); len(reasons) > 0 {
				step.Reason = reasons[0]
			}
			switch {
			case kind == model.GenAIStepTool && apm.IsToolReturned(s.ErrorType):
				step.Returned = true
				out.ToolReturned++
			case kind == model.GenAIStepTool:
				out.ToolErrors++
			default:
				errorTypes = append(errorTypes, s.ErrorType) // 工具的失败标在那一步上，不当成整次的出错原因
			}
		}
		if len(out.Steps) < maxSteps {
			out.Steps = append(out.Steps, step)
		} else {
			out.StepsTruncated = true
		}
	}
	out.Failed = apm.CallFailed(agents, agentsFailed, lastChatFailed)
	out.WaitingModelMs = math.Round(float64(coveredDuration(waiting)) / float64(time.Millisecond))
	out.Models = sortedKeys(models)
	if reasons := callReasons(out.Failed, nonEmptyAll(errorTypes), finishes); len(reasons) > 0 {
		out.Reason = reasons[0]
	}
	if out.Usual = usualOf(history, f.use, cs.TraceID); out.Usual != nil {
		out.Usual.RoundsDiff = round1(float64(out.Rounds) - out.Usual.Rounds)
		out.Usual.RoundsVs = roundsVs(out.Usual.RoundsDiff)
	}
	return out, nil
}

// interval 一段时间 [from, to)
type interval struct{ from, to time.Time }

// coveredDuration 几段时间合起来盖住多长：并行问模型时段会重叠，重叠的部分只算一次
func coveredDuration(spans []interval) time.Duration {
	sort.Slice(spans, func(i, j int) bool { return spans[i].from.Before(spans[j].from) })
	var total time.Duration
	var cur *interval
	for i := range spans {
		s := spans[i]
		switch {
		case cur == nil:
			cur = &s
		case !s.from.After(cur.to):
			if s.to.After(cur.to) {
				cur.to = s.to
			}
		default:
			total += cur.to.Sub(cur.from)
			cur = &s
		}
	}
	if cur != nil {
		total += cur.to.Sub(cur.from)
	}
	return total
}

// usualOf 同一用途最近 usualBasis 次的中间值；之前没有调用时为 nil
func usualOf(history []apm.GenAICallRow, use model.GenAIUse, exceptTrace string) *model.GenAIUsual {
	same := make([]apm.GenAICallRow, 0, len(history))
	for _, r := range history {
		if r.TraceID == exceptTrace {
			continue
		}
		if u := rowUse(r); u.Service == use.Service && u.Namespace == use.Namespace && u.Key == use.Key && (use.Environment == "" || u.Environment == use.Environment) {
			same = append(same, r)
		}
	}
	if len(same) == 0 {
		return nil
	}
	sort.Slice(same, func(i, j int) bool { return same[i].StartedAt.After(same[j].StartedAt) })
	if len(same) > usualBasis {
		same = same[:usualBasis]
	}
	rounds, tokens, durations := make([]float64, len(same)), make([]float64, len(same)), make([]float64, len(same))
	for i, r := range same {
		rounds[i], tokens[i], durations[i] = float64(r.Rounds), float64(r.Tokens.Total()), r.DurationMs
	}
	return &model.GenAIUsual{
		Rounds: round1(median(rounds)), Tokens: int64(math.Round(median(tokens))), DurationMs: math.Round(median(durations)), Basis: len(same),
	}
}

// BuildContent 每一轮问模型的内容（服务没采集时 Captured 为 false、没有步骤）
func BuildContent(cs *apm.GenAICallSpans) (*model.GenAIContent, error) {
	f, err := factsOf(cs)
	if err != nil {
		return nil, err
	}
	out := &model.GenAIContent{Captured: cs.ContentCaptured, Steps: []model.GenAIContentStep{}, Truncated: cs.ContentTruncated}
	if !cs.ContentCaptured {
		return out, nil
	}
	for _, s := range f.spans {
		if round, ok := f.rounds[s.SpanID]; ok {
			out.Steps = append(out.Steps, model.GenAIContentStep{
				SpanID: s.SpanID, Round: round, SystemInstructions: s.SystemInstructions, InputMessages: s.InputMessages, OutputMessages: s.OutputMessages,
			})
		}
	}
	return out, nil
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

func nonEmptyAll(in []string) []string {
	out := in[:0:0]
	for _, s := range in {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// roundsSameWithin 和平时差不到这么多轮算「差不多」
const roundsSameWithin = 0.5

func roundsVs(diff float64) string {
	switch {
	case diff > roundsSameWithin:
		return "more"
	case diff < -roundsSameWithin:
		return "less"
	}
	return "same"
}
