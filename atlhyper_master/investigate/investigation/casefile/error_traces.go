// 上下文里「最近错误 Traces」一节：事件成员背后的链路服务（按命名空间、服务名、环境认，⛔ 不按名字的开头相近认）在这一轮里出错的请求
package casefile

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master/shared/untrusted"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// maxErrorTraces 最多列几条
const maxErrorTraces = 5

// workloadKinds 实体类型 → K8s 类型（能按工作负载反查链路服务的几种）
var workloadKinds = map[string]string{"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet"}

// tracedServicesOf 这几个实体背后是链路里的哪些服务：服务实体就是它自己（写的是 K8s Service 名时反查），入口按它的 K8s Service 反查，
// Pod 与工作负载按 K8s 落点反查；认不出的不算
func tracedServicesOf(snap *cluster.ClusterSnapshot, entities []*database.AIOpsIncidentEntity) []serviceresolve.TracedIdentity {
	r := serviceresolve.Of(snap)
	var out []serviceresolve.TracedIdentity
	add := func(ids ...serviceresolve.TracedIdentity) {
		for _, id := range ids {
			if id.Name != "" && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	for _, e := range entities {
		ns, typ, name := aiops.SplitEntityKey(e.EntityKey)
		switch typ {
		case "service":
			if id, ok := aiops.ParseServiceKey(e.EntityKey); ok {
				resolved, _ := r.ServiceNamed(id.Namespace, id.Name)
				if resolved.Env == "" {
					resolved.Env = id.Env
				}
				add(resolved)
			}
		case "ingress":
			if id, ok := r.TracedIdentityOf(ns, name); ok {
				add(id)
			}
		case "pod":
			if kind, workload := r.PodWorkload(ns, name); workload != "" {
				add(r.TracedIdentitiesOf(ns, kind, workload)...)
			}
		default:
			if kind := workloadKinds[typ]; kind != "" {
				add(r.TracedIdentitiesOf(ns, kind, name)...)
			}
		}
	}
	return out
}

// sameNameElsewhere 快照的服务清单里与 ids 同名、但命名空间或环境不同的服务（「命名空间/名字（环境）」）
func sameNameElsewhere(services []apm.APMService, ids []serviceresolve.TracedIdentity) []string {
	var out []string
	for i := range services {
		a := &services[i]
		named, ours := false, false
		for _, id := range ids {
			if id.Name == a.Name {
				named = true
				ours = ours || (id.Namespace == a.Namespace && (id.Env == "" || id.Env == a.Environment))
			}
		}
		if !named || ours {
			continue
		}
		label := a.Namespace + "/" + a.Name
		if a.Environment != "" {
			label += "（" + a.Environment + "）"
		}
		if !slices.Contains(out, label) {
			out = append(out, label)
		}
	}
	slices.Sort(out)
	return out
}

// buildErrorTraces 先按时间（from 起，与 K8s 事件、错误分组同一个窗口）过滤再取最近的 maxErrorTraces 条。
// 成员背后没有链路服务时为空串（这一节不出现）；快照拿不到、窗口里没有、只列了一部分各写各的
func buildErrorTraces(snap *cluster.ClusterSnapshot, entities []*database.AIOpsIncidentEntity, from time.Time, loc *time.Location) string {
	ids := tracedServicesOf(snap, entities)
	if len(ids) == 0 {
		return ""
	}
	if snap.OTel == nil {
		return "没读到（这一轮的快照里没有链路数据），不能据此说没有出错的请求。"
	}
	if snap.OTel.Unread(cluster.OTelSignalRecentTraces) {
		return "没读到（这一轮没查到最近的请求），不能据此说没有出错的请求。"
	}
	asOf := ""
	if at, reused := snap.OTel.ReusedFrom(cluster.OTelSignalRecentTraces); reused {
		asOf = fmt.Sprintf("快照里的请求是 %s 查到的，那之后的没查到。", modeltime.Stamp(at, loc))
	}
	names := map[string]bool{}
	for _, id := range ids {
		names[id.Name] = true
	}
	var hits []apm.TraceSummary
	for _, t := range snap.OTel.RecentTraces {
		if t.HasError && names[t.RootService] && !t.Timestamp.Before(from) {
			hits = append(hits, t)
		}
	}
	if len(hits) == 0 {
		return fmt.Sprintf("快照里最近的 %d 条请求中，没有从这些服务开始、这一轮里出错的。快照只留最近的一小段，更早的要另查。", len(snap.OTel.RecentTraces)) + asOf
	}
	slices.SortStableFunc(hits, func(a, b apm.TraceSummary) int { return b.Timestamp.Compare(a.Timestamp) })
	var b strings.Builder
	for _, t := range hits[:min(len(hits), maxErrorTraces)] {
		fmt.Fprintf(&b, "- [%s] %s %s · 耗时 %.0f 毫秒 · %d 段 · 错误：%s\n",
			modeltime.Stamp(t.Timestamp, loc), untrusted.Line(t.RootService), untrusted.Line(t.RootOperation), t.DurationMs, t.SpanCount, untrusted.Line(t.ErrorMessage))
	}
	if n := len(hits) - maxErrorTraces; n > 0 {
		fmt.Fprintf(&b, "- 另有 %d 条更早的没列。\n", n)
	}
	if others := sameNameElsewhere(snap.OTel.APMServices, ids); len(others) > 0 {
		fmt.Fprintf(&b, "这几条只带服务名，不带命名空间与环境；集群里还有同名的 %s，是不是这起事件的服务要再核实。\n", strings.Join(others, "、"))
	}
	b.WriteString(asOf)
	return strings.TrimRight(b.String(), "\n")
}
