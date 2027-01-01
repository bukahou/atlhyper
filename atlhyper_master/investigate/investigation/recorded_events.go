// atlhyper_master_v2/aiops/enricher/recorded_events.go
// 事件分析上下文：事件进行期间记下的成员 K8s 事件（含 Normal）。持久化的只有 Warning，且 K8s 只保留约 1 小时，
// 拉取镜像、结束容器这类 Normal 事件事后只在这一份里
package investigation

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/atlhyper_master/shared/untrusted"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/truncate"
)

// collectRecordedEvents 记下的里与窗口有交集、上面的持久化 Warning 没有的（同一对象同一原因算同一条），按最近一次倒序，最多 MaxEventEntries 行。
// failed 没读到
func (e *Enricher) collectRecordedEvents(ctx context.Context, incidentID string, persisted []*database.ClusterEvent, from, to time.Time) (out []*database.AIOpsIncidentK8sEvent, failed bool) {
	rows, err := e.incidentRepo.ListK8sEvents(ctx, incidentID)
	if err != nil {
		log.Warn("读事件进行期间记下的 K8s 事件失败", "incident", incidentID, "err", err)
		return nil, true
	}
	covered := map[[4]string]bool{}
	for _, p := range persisted {
		covered[[4]string{p.InvolvedKind, p.InvolvedNamespace, p.InvolvedName, p.Reason}] = true
	}
	for _, r := range rows {
		if r.LastAt.Before(from) || r.FirstAt.After(to) || covered[[4]string{r.InvolvedKind, r.Namespace, r.Name, r.Reason}] {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastAt.After(out[j].LastAt) })
	if len(out) > MaxEventEntries {
		out = out[:MaxEventEntries]
	}
	return out, false
}

// renderRecordedEvents 接在持久化的 Warning 后面；一条都没有时为空串（上下文与改版前一样）
func renderRecordedEvents(rows []*database.AIOpsIncidentK8sEvent, total int, loc *time.Location) string {
	if total == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n事件进行期间记下的成员 K8s 事件（上面没有的，含 Normal；K8s 里多半已过期）：\n")
	for _, r := range rows {
		target := r.Name
		if r.Namespace != "" {
			target = r.Namespace + "/" + r.Name
		}
		fmt.Fprintf(&b, "- [%s %s] %s %s（累计 %d 次，首次 %s，最近 %s）\n  %s\n",
			r.InvolvedKind, target, r.Type, r.Reason, r.Count,
			modeltime.Stamp(r.FirstAt, loc), modeltime.Stamp(r.LastAt, loc),
			truncate.Runes(untrusted.Line(r.Message), maxEventMessageRunes, "…"))
	}
	if omitted := total - len(rows); omitted > 0 {
		fmt.Fprintf(&b, "… 另有 %d 条因长度限制省略\n", omitted)
	}
	return b.String()
}
