package model

import (
	"encoding/json"
	"strconv"
	"strings"
)

// 一条成功条件为什么没算达标（PlanCriterionResult.Outcome）
const (
	PlanUnmetNotMet  = "not_met" // 读到了，没达标
	PlanUnmetNoData  = "no_data" // 期满了还读不到
	PlanUnmetPartial = "partial" // 只看得到一部分（滚动完成之后 Pod 重建过）
	PlanUnmetTooFew  = "too_few" // 判定窗口里请求太少
)

// PlanCriterionResult 下结论那一刻一条没达标（或没法判）的成功条件：哪一条、要多少、读到多少
type PlanCriterionResult struct {
	Metric    string `json:"metric"`
	EntityKey string `json:"entityKey"`
	// Service 服务指标对的链路服务名；其余为空串
	Service string  `json:"service"`
	Op      string  `json:"op"`
	Value   float64 `json:"value"` // 阈值
	// Actual 读到的数；读不到为 null
	Actual *float64 `json:"actual"`
	// Samples 判定窗口里的请求数（服务指标用；其余、读不到时为 0）
	Samples int64  `json:"samples"`
	Outcome string `json:"outcome"`
}

// UnmetJSON 存进库的写法；没有时为空串
func UnmetJSON(list []PlanCriterionResult) string {
	if len(list) == 0 {
		return ""
	}
	b, err := json.Marshal(list)
	if err != nil {
		return "" // 只有字符串与有限的数，编码不会出错；真出错时记成「没记」
	}
	return string(b)
}

// ParseUnmet 读回库里存的；空串（没记）为空数组
func ParseUnmet(s string) ([]PlanCriterionResult, error) {
	out := []PlanCriterionResult{}
	if s == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// PlanUnmetText 没达标的几条写成一句（给模型看、写进通知）：「checkout 的 P99 延迟 2000 毫秒（要 ≤ 260）、payment 的错误率读不到」；没有为空串
func PlanUnmetText(list []PlanCriterionResult) string {
	parts := make([]string, 0, len(list))
	for _, r := range list {
		parts = append(parts, r.text())
	}
	return strings.Join(parts, "、")
}

func (r PlanCriterionResult) text() string {
	name, unit := planCriterionName(r.Metric)
	if r.Service != "" {
		name = r.Service + " 的" + name
	}
	switch {
	case r.Outcome == PlanUnmetNoData || r.Actual == nil:
		return name + "读不到"
	case r.Outcome == PlanUnmetTooFew:
		return name + "没法判（判定窗口里只有 " + strconv.FormatInt(r.Samples, 10) + " 个请求）"
	case r.Outcome == PlanUnmetPartial:
		return name + "看不全"
	case r.Metric == CriterionAvailable:
		return "可用副本只有期望的 " + formatRatio(*r.Actual)
	case r.Metric == CriterionServiceErrorRate:
		return name + " " + formatRatio(*r.Actual) + "（要 ≤ " + formatRatio(r.Value) + "）"
	}
	return name + " " + formatNumber(*r.Actual) + " " + unit + "（要 ≤ " + formatNumber(r.Value) + "）"
}

// planCriterionName 指标的叫法与单位
func planCriterionName(metric string) (name, unit string) {
	switch metric {
	case CriterionAvailable:
		return "可用副本", ""
	case CriterionRestarts:
		return "期间容器被终止", "次"
	case CriterionOOMKills:
		return "期间因内存超限被终止", "次"
	case CriterionServiceP99:
		return " P99 延迟", "毫秒"
	case CriterionServiceErrorRate:
		return "错误率", ""
	}
	return metric, ""
}

// formatNumber 整数不带小数，否则最多一位
func formatNumber(v float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0")
}

// formatRatio 0–1 的比例写成百分数，最多两位小数
func formatRatio(v float64) string {
	s := strconv.FormatFloat(v*100, 'f', 2, 64)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".") + "%"
}
