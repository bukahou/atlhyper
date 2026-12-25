package toolbase

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/ai/untrusted"
)

// EgressRedactionsMetric 出口兜底遮挡的计数（属性 channel、kind、tool）；经 Master 已有的指标导出
const EgressRedactionsMetric = "atlhyper.ai.egress.redactions"

// meterName 本包在 OpenTelemetry 里的名字
const meterName = "AtlHyper/atlhyper_master_v2/ai/toolbase"

// ChannelBackground 后台摘要（不经工具，只有提示词这一个出口）在指标里的通道名
const ChannelBackground Channel = "background"

// egressCounter 出口遮挡的计数器：只计数，⛔ 不记原文
type egressCounter struct {
	counter metric.Int64Counter
}

func newEgressCounter(m metric.Meter) egressCounter {
	if m == nil {
		m = otel.Meter(meterName)
	}
	c, err := m.Int64Counter(EgressRedactionsMetric,
		metric.WithDescription("交给外部模型或 MCP 客户端的文本里，兜底换成占位的疑似凭据处数"),
		metric.WithUnit("{redaction}"))
	if err != nil {
		// 指标建不起来不影响遮挡本身（替换照做），只少了计数
		log.Warn("出口遮挡的计数器建立失败", "err", err)
	}
	return egressCounter{counter: c}
}

// record 记一次出口遮挡：指标按通道、类别、工具加，日志一行（⛔ 不含原文）
func (e egressCounter) record(ctx context.Context, channel Channel, tool string, counts []scrub.Count) {
	if len(counts) == 0 {
		return
	}
	for _, c := range counts {
		if e.counter != nil {
			e.counter.Add(ctx, int64(c.Count), metric.WithAttributes(
				attribute.String("channel", string(channel)),
				attribute.String("kind", string(c.Kind)),
				attribute.String("tool", tool)))
		}
		log.Info("出口遮挡了疑似凭据", "channel", channel, "tool", tool, "kind", c.Kind, "count", c.Count)
	}
}

// promptEgress 提示词出口用的计数器（全局的 OpenTelemetry；Master 装配好指标导出之前建的也会接上）
var promptEgress = newEgressCounter(nil)

// ScrubMaterial 交给外部模型的事件材料（深度分析、复盘起草、后台摘要的用户消息）过一遍兜底。
// 各节放进界线时已遮过一遍（untrusted.Clean），所以按材料里现有的占位计数，不按这一遍换了几处
func ScrubMaterial(ctx context.Context, channel Channel, text string) string {
	out, _ := scrub.Text(untrusted.HideInvisible(text))
	promptEgress.record(ctx, channel, "prompt", scrub.Placeholders(out))
	return out
}

// ScrubPrompt 交给外部模型的续聊回放（历史问答与工具结果）过一遍兜底：
// 看不见的字符换成占位，疑似凭据换掉的只计数（指标、日志），⛔ 不改变调用流程
func ScrubPrompt(ctx context.Context, channel Channel, source, text string) string {
	out, _ := ScrubPromptCounted(ctx, channel, source, text)
	return out
}

// ScrubPromptCounted 同 ScrubPrompt，另返回换了几处（要告诉写这段话的人时用）
func ScrubPromptCounted(ctx context.Context, channel Channel, source, text string) (string, int) {
	out, counts := scrub.Text(untrusted.HideInvisible(text))
	promptEgress.record(ctx, channel, source, counts)
	return out, scrub.Total(counts)
}

// egressError 执行失败的说明过了兜底：交出去的文字换过，错误的类型（errors.Is / As）不变
type egressError struct {
	msg   string
	cause error
}

func (e *egressError) Error() string { return e.msg }
func (e *egressError) Unwrap() error { return e.cause }

// scrubError 执行失败的说明过兜底；没有要换的原样返回
func scrubError(err error) (error, []scrub.Count) {
	msg, counts := outgoing(err.Error())
	if msg == err.Error() {
		return err, nil
	}
	return &egressError{msg: msg, cause: err}, counts
}
