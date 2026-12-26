// call_minutes.go 一个服务调数据库、集群外面的地址，每一分钟自己的数：主控据此看出一个服务变慢、失败，
// 多出来的是不是都花在那一处上。那一处自己不上报链路，只有调用一侧记着。

package apm

import (
	"fmt"
	"strings"
)

// MaxMinuteCalls 快照里最多几组带每分钟的数（按调用次数从多到少）
const MaxMinuteCalls = 300

// CallMinutes 一个调用方对一处的调用。各列从 From 那一分钟起一分钟一格，没有调用的那一格是 0
type CallMinutes struct {
	ClientCallKey
	From   int64   `json:"t"` // 第一格是哪一分钟（Unix 秒，集群的钟）
	Count  []int64 `json:"n"`
	Errors []int64 `json:"e,omitempty"` // 没有失败的不带
	SumUs  []int64 `json:"d"`           // 耗时合计（微秒）
	// Addresses 数据库调用：这一组调到的地址，照应用自己写的、去重排序；没报的、旧版 Station 为空，超过 MaxCallAddresses 个的只有一部分。
	// 不在分组键里：一个库分几个地址调时，拓扑里照旧是一组
	Addresses []string `json:"a,omitempty"`
}

// MaxCallAddresses 一组调用最多认几个地址；多于它的取到 MaxCallAddresses+1 个为止，看得出没取全
const MaxCallAddresses = 8

// CallMinute 其中一分钟
type CallMinute struct {
	Start, Count, Errors int64
	SumMs                float64
}

// List 有调用的各分钟，从早到晚
func (c *CallMinutes) List() []CallMinute {
	var out []CallMinute
	for i, n := range c.Count {
		if n == 0 || i >= len(c.SumUs) {
			continue
		}
		m := CallMinute{Start: c.From + int64(i)*60, Count: n, SumMs: float64(c.SumUs[i]) / 1000}
		if i < len(c.Errors) {
			m.Errors = c.Errors[i]
		}
		out = append(out, m)
	}
	return out
}

// Outside 这一组调的是数据库，或集群外面的地址（写得出完整域名、不是集群里的服务名）：对端自己有链路的不用按调用一侧看
func (k *ClientCallKey) Outside() bool {
	if k.DBSystem != "" {
		return true
	}
	host := strings.TrimSuffix(strings.ToLower(k.PeerHost), ".")
	return strings.Contains(host, ".") && !strings.HasSuffix(host, ".svc") && !strings.Contains(host, ".svc.")
}

// SQLCallMinutes 按分钟的合计（ClickHouse 的写法）：第几分钟 → 次数、失败数、耗时合计。与别的汇总写在同一条查询里，不多扫一遍
func SQLCallMinutes(failed string) string {
	const minute = "toUInt64(intDiv(toUnixTimestamp64Nano(Timestamp), 60000000000))"
	sums := "sumMap([" + minute + "], [toUInt64(1)], [toUInt64(" + failed + ")], [toUInt64(Duration)])"
	cols := make([]string, 4)
	for i, name := range []string{"minutes", "minuteCalls", "minuteErrors", "minuteNs"} {
		cols[i] = fmt.Sprintf("tupleElement(%s, %d) AS %s", sums, i+1, name)
	}
	return strings.Join(cols, ",\n\t\t       ")
}

// CallMinutesFromSums SQLCallMinutes 查出来的四列（按分钟从早到晚）→ 一分钟一格
func CallMinutesFromSums(key ClientCallKey, minutes, calls, errs, sumNs []uint64) (CallMinutes, error) {
	out := CallMinutes{ClientCallKey: key}
	if len(minutes) == 0 || len(minutes) != len(calls) || len(minutes) != len(errs) || len(minutes) != len(sumNs) {
		return out, fmt.Errorf("各分钟的几列长短不同：%d %d %d %d", len(minutes), len(calls), len(errs), len(sumNs))
	}
	first, last := minutes[0], minutes[len(minutes)-1]
	if last < first || last-first > 24*60 {
		return out, fmt.Errorf("各分钟的次序不对：%d 到 %d", first, last)
	}
	n := last - first + 1
	out.From, out.Count, out.SumUs = int64(first)*60, make([]int64, n), make([]int64, n)
	for i, m := range minutes {
		if m < first || m > last {
			return out, fmt.Errorf("各分钟的次序不对：%d 在 %d 到 %d 之外", m, first, last)
		}
		out.Count[m-first], out.SumUs[m-first] = int64(calls[i]), int64(sumNs[i]/1000)
		if errs[i] > 0 {
			if out.Errors == nil {
				out.Errors = make([]int64, n)
			}
			out.Errors[m-first] = int64(errs[i])
		}
	}
	return out, nil
}
