// atlhyper_master_v2/aiops/enricher/impacts_context.go
// 「归并关系」一节里被这一起连带、自己没开事件的对象：每个一行（经哪条路、失败次数、峰值错误率、首次与最近）
package investigation

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model/testtools"
)

// MaxAffectedEntries 上下文里最多列几个被连带的对象，其余只报个数
const MaxAffectedEntries = 20

// writeAffected 被连带对象各一行；没有时不写
func writeAffected(b *strings.Builder, affected []aiops.IncidentAffected, loc *time.Location) {
	if len(affected) == 0 {
		return
	}
	fmt.Fprintf(b, "被这起事件连带、自己没开事件的对象 %d 个（调用方调它失败、入口 5xx、外部探测失败，过了门槛的才列；它们不是事件，不另外调查）：\n", len(affected))
	for _, a := range affected[:min(len(affected), MaxAffectedEntries)] {
		fmt.Fprintf(b, "- %s：%s，首次 %s、最近 %s\n", aiops.DescribeEntity(a.EntityKey), affectedEvidenceText(a),
			stamp(a.FirstSeen.In(locOr(loc, a.FirstSeen))), stamp(a.LastSeen.In(locOr(loc, a.LastSeen))))
	}
	if omitted := len(affected) - MaxAffectedEntries; omitted > 0 {
		fmt.Fprintf(b, "… 另有 %d 个因长度限制没有列出\n", omitted)
	}
}

// affectedEvidenceText 经哪条路、失败了多少（按证据来源写）
func affectedEvidenceText(a aiops.IncidentAffected) string {
	via := aiops.DescribeEntity(a.Via)
	peak := ""
	if a.PeakErrorPct != nil {
		peak = fmt.Sprintf("（峰值错误率 %.1f%%）", *a.PeakErrorPct)
	}
	switch a.Source {
	case aiops.ImpactSourceCallerEdge:
		return fmt.Sprintf("调 %s 失败 %d 次%s（调用方自己的记录，最近 15 分钟内最多的一次）", via, a.FailedCalls, peak)
	case aiops.ImpactSourceIngressSLO:
		return fmt.Sprintf("转给 %s 的请求 5xx %d 次%s（最近 5 分钟内最多的一次）", via, a.FailedCalls, peak)
	case aiops.ImpactSourceProbe:
		return fmt.Sprintf("经 %s，外部探测连续失败 %d 次", via, a.FailedCalls)
	}
	return fmt.Sprintf("经 %s 失败 %d 次%s", via, a.FailedCalls, peak)
}

// visibleAffected 去掉在测试工具名单命名空间里的对象（与同时段、同组的事件同一条规则）
func visibleAffected(affected []aiops.IncidentAffected, list testtools.List) []aiops.IncidentAffected {
	if list.IsEmpty() {
		return affected
	}
	kept := make([]aiops.IncidentAffected, 0, len(affected))
	for _, a := range affected {
		if !list.HasNamespace(namespaceOf(a.EntityKey)) {
			kept = append(kept, a)
		}
	}
	return kept
}
