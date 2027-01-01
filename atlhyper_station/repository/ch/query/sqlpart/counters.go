package sqlpart

// GaugeCounterDelta ClickHouse SQL: counter-reset-safe delta for Linkerd gauge counters.
// Reset detection: if peak > latest, a counter reset occurred within the window.
// Normal: latest - earliest; Reset: (peak - earliest) + latest.
const GaugeCounterDelta = `if(max(Value) > argMax(Value, TimeUnix),
    (max(Value) - argMin(Value, TimeUnix)) + argMax(Value, TimeUnix),
    argMax(Value, TimeUnix) - argMin(Value, TimeUnix))`

// CounterRateExpr 按 counter-reset-safe delta 除以时间跨度，得到 per-second rate。
// 使用场景：5min 等短窗口，reset 概率极低，单次 reset 处理足够。
// 对于长窗口（1d/7d/30d），应改用 lagInFrame 的 Prometheus 完整算法
// （参见 queryIngressSLO 的 countQuery）。
// 导出为包外可用，供 ch 包内 summary.go 等其他位置共享同一算法。
const CounterRateExpr = GaugeCounterDelta + ` /
    (toUnixTimestamp(argMax(TimeUnix, TimeUnix)) - toUnixTimestamp(argMin(TimeUnix, TimeUnix)))`

// TwoSamples 有两次采样才算得出速率。按时刻数，不按行数：同一次采样可能重送而存了两行
const TwoSamples = "max(TimeUnix) > min(TimeUnix)"

// 一条序列 = 同一个 Pod、同一组属性
const RuntimeSeriesKey = "cityHash64(mapKeys(Attributes), mapValues(Attributes))"
