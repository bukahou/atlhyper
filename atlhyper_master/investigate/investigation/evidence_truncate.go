package investigation

// truncLevel 截断档位：0 = 完整；越大删得越多。
// 顺序原则：越是直接证据越晚删 —— 同时段事件 → 历史模式 → K8s event → 时间线 → 实体
type truncLevel struct {
	concurrent, historical, events, timeline, entities fraction
}

// newest 按时间从早到晚排的一节（时间线）取最近的那一部分：缩材料时先留最近的进展
func newest[T any](s []T, f fraction) []T {
	return s[len(s)-len(applyFraction(s, f)):]
}

// fraction 保留比例
type fraction int

const (
	keepAll fraction = iota
	keepHalf
	keepFew // 最多 fewEntries 条
	keepNone
)

// fewEntries 缩到最短时时间线、实体仍各留几条：最近的进展与最要紧的对象不整节丢掉
const fewEntries = 5

// applyFraction 重要的（或最近的）排在前面的一节取前面那一部分
func applyFraction[T any](s []T, f fraction) []T {
	switch f {
	case keepHalf:
		return s[:(len(s)+1)/2]
	case keepFew:
		return s[:min(len(s), fewEntries)]
	case keepNone:
		return nil
	default:
		return s
	}
}

var truncLevels = []truncLevel{
	{keepAll, keepAll, keepAll, keepAll, keepAll},
	{keepNone, keepAll, keepAll, keepAll, keepAll},
	{keepNone, keepHalf, keepAll, keepAll, keepAll},
	{keepNone, keepNone, keepAll, keepAll, keepAll},
	{keepNone, keepNone, keepHalf, keepAll, keepAll},
	{keepNone, keepNone, keepHalf, keepHalf, keepAll},
	{keepNone, keepNone, keepHalf, keepHalf, keepHalf},
	{keepNone, keepNone, keepNone, keepFew, keepHalf},
	{keepNone, keepNone, keepNone, keepFew, keepFew},
}
