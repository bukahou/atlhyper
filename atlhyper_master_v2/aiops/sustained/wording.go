package sustained

import (
	"fmt"
	"math"
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
)

var kindWords = [kindCount]string{"错误率", "P95", "每分钟请求数", "5 分钟的错误日志"}

// amountWords 一个数带单位；数照实给，只去掉用不着的小数
func amountWords(unit aiops.UsualUnit, v float64) string {
	n := fmt.Sprintf("%.0f", v)
	if v != 0 && math.Abs(v) < 10 {
		n = strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0")
	}
	switch unit {
	case aiops.UsualMs:
		return n + " 毫秒"
	case aiops.UsualPercent:
		if v != 0 && v < 1 {
			n = fmt.Sprintf("%.2f", v)
		}
		return n + "%"
	case aiops.UsualPerMinute:
		return n + " 个"
	}
	return n + " 条"
}

// usualWords 「前 7 天这个时候最高 240 毫秒，变差之前几小时 230 毫秒」
func usualWords(kind Kind, u aiops.WorseThanUsual) string {
	extreme := "最高"
	if kind == KindRequests {
		extreme = "至少"
	}
	var parts []string
	if u.SameTime != nil {
		parts = append(parts, fmt.Sprintf("前 %d 天这个时候%s %s", u.Days, extreme, amountWords(u.Unit, *u.SameTime)))
	}
	if u.Earlier != nil {
		parts = append(parts, "变差之前的几小时 "+amountWords(u.Unit, *u.Earlier))
	}
	return strings.Join(parts, "，")
}

// describe 给人看的一句，与给模型的一句；主控刚启动、还没重新读到数时只说从什么时候起
func describe(f Finding, known bool) (detail, forModel string) {
	since := f.Since.UTC().Format("15:04") + " UTC"
	if !known {
		detail = kindWords[f.Kind] + "从 " + since + " 起比平时差，还没好"
		return detail, detail
	}
	detail = fmt.Sprintf("%s %s，平时：%s；从 %s 起一直没好", kindWords[f.Kind], amountWords(f.Usual.Unit, f.Usual.Now), usualWords(f.Kind, f.Usual), since)
	forModel = fmt.Sprintf("%s（现在的数看最近 %d 分钟以内的；平时的数取自按整点小时的统计）", detail, int(windowOf.Minutes()))
	return detail, forModel
}
