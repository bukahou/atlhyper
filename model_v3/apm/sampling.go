// sampling.go 应用只送一部分链路（采样）时，收到的一段抵几个请求。
//
// 按概率采样的约定（OpenTelemetry「TraceState: Probability Sampling」）：段的 tracestate 里有一项
// ot=…;th:<十六进制>，是 56 位的丢弃门槛，末尾的零可以省。送来的概率 = 1 - 门槛 / 2^56，一段抵 1 / 概率 个。
// 采集器的 probabilistic_sampler、新一代的概率采样器会写它；各语言 SDK 现在默认的按比例采样
// （OTEL_TRACES_SAMPLER=traceidratio）不写，那种从数据里认不出比例，见 PartlySent。

package apm

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const (
	// MaxSpanWeight 一段最多抵这么多个。tracestate 会从集群外面的请求头里带进来，写着多小的概率都行，不能让一个请求变成几亿个
	MaxSpanWeight = 10000

	thresholdDigits = 14 // 56 位
	thresholdRange  = 1 << 56
	// otMember 在前面补一个逗号的 tracestate 里找 ot 那一项的值；threshold 再在前后各补一个分号的值里找 th。
	// ClickHouse 与 Go 共用。⛔ 不写问号：查询的驱动把 SQL 里的每个问号都当成参数的位置，字符串里的也算；
	// ⛔ 也不写花括号：同一行里花括号中间有冒号，驱动就当成带名字的参数，整条查询失败。所以位数另外查
	otMember  = ",[ \t]*ot=([^,]*)"
	threshold = ";th:([0-9a-f]+)[; \t]"
	// notSampled 抵的个数与 1 差不到这么多，当成没有采样
	notSampled = 0.001
)

var otMemberRegex, thresholdRegex = regexp.MustCompile(otMember), regexp.MustCompile(threshold)

// SpanWeight 带着这份 tracestate 的一段抵几个请求；没写比例为 1
func SpanWeight(traceState string) float64 {
	ot := otMemberRegex.FindStringSubmatch("," + traceState)
	if ot == nil {
		return 1
	}
	digits := thresholdRegex.FindStringSubmatch(";" + ot[1] + ";")
	if digits == nil || len(digits[1]) > thresholdDigits {
		return 1
	}
	rejected, err := strconv.ParseUint(digits[1]+strings.Repeat("0", thresholdDigits-len(digits[1])), 16, 64)
	if err != nil {
		return 1
	}
	return min(MaxSpanWeight, thresholdRange/float64(thresholdRange-rejected))
}

// SQLSpanWeight SpanWeight 的 SQL 写法，column 是放 tracestate 的那一列。
// 十六进制补满 14 位是 7 个字节、高位在前；reinterpretAsUInt64 按低位在前读，所以先倒过来
func SQLSpanWeight(column string) string {
	digits := "extract(concat(';', extract(concat(',', " + column + "), '" + otMember + "'), ';'), '" + threshold + "')"
	rejected := fmt.Sprintf("reinterpretAsUInt64(reverse(unhex(rightPad(%s, %d, '0'))))", digits, thresholdDigits)
	return fmt.Sprintf("if(%s = '', 1., if(length(%s) > %d, 1., least(%d., %d. / (%d - %s))))",
		column, digits, thresholdDigits, MaxSpanWeight, uint64(thresholdRange), uint64(thresholdRange), rejected)
}

// WeightOf 收到 received 个、估计一共 estimated 个：平均一个抵几个。没有采样为 0（不随数据传）
func WeightOf(received int64, estimated float64) float64 {
	if received <= 0 || estimated <= float64(received)*(1+notSampled) {
		return 0
	}
	return math.Round(estimated/float64(received)*10000) / 10000
}

// Estimated 收到 n 个、平均一个抵 weight 个：估计一共几个。weight 不大于 1（没有采样、旧版 Station 不带）时原样
func Estimated(n int64, weight float64) int64 {
	if weight <= 1 {
		return n
	}
	return int64(math.Round(float64(n) * weight))
}

// EstimatedRequests 估计一共几个请求（SpanCount 是收到的）
func (s *APMService) EstimatedRequests() int64 { return Estimated(s.SpanCount, s.Weight) }

// EstimatedErrors 估计一共几个失败（ErrorCount 是收到的）
func (s *APMService) EstimatedErrors() int64 { return Estimated(s.ErrorCount, s.Weight) }

// EstimatedRequests 估计一共几个请求
func (o *OperationStats) EstimatedRequests() int64 { return Estimated(o.SpanCount, o.Weight) }

// EstimatedErrors 估计一共几个失败
func (o *OperationStats) EstimatedErrors() int64 { return Estimated(o.ErrorCount, o.Weight) }

// Total 估计一共几个请求；没有采样（与存着的旧的小时）就是收到的个数
func (s *RequestStats) Total() float64 { return max(s.Estimated, float64(s.Count)) }
