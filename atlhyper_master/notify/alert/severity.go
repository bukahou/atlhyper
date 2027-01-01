// 严重度四档及其比较
package alert

import "AtlHyper/atlhyper_master/shared/severity"

// Severity 严重度，取值与先后就是 AIOps 事件的那四档（shared/severity）
type Severity string

const (
	SeverityLow      Severity = severity.Low
	SeverityMedium   Severity = severity.Medium
	SeverityHigh     Severity = severity.High
	SeverityCritical Severity = severity.Critical
)

// 事件以外的来源，严重度是定死的
const (
	HeartbeatSeverity     = SeverityCritical // Station 失联
	TelemetryGapSeverity  = SeverityHigh     // 监控数据断了
	TelemetryNoteSeverity = SeverityMedium   // 数据还在、只是告诉一声的（如一台节点的采集停了）
)

// ParseSeverity 把字符串解析为严重度；只接受四档的小写写法
func ParseSeverity(text string) (Severity, bool) {
	if severity.Rank(text) == 0 {
		return "", false
	}
	return Severity(text), true
}

// Rank 档位序号：low=1 … critical=4；认不出的取值为 0
func (s Severity) Rank() int { return severity.Rank(string(s)) }

// AtLeast 严重度是否达到门槛。
//
// 认不出的严重度不满足任何门槛（宁可不发，也不把来历不明的告警当高严重度）；
// 认不出的门槛按最低处理（配置坏了不应让告警全部发不出去）
func (s Severity) AtLeast(min Severity) bool {
	rank := s.Rank()
	return rank > 0 && rank >= min.Rank()
}

// MaxSeverity 两者中较高的一档
func MaxSeverity(a, b Severity) Severity {
	if b.Rank() > a.Rank() {
		return b
	}
	return a
}
