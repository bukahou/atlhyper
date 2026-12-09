package aiops

import (
	"strconv"

	"AtlHyper/model_v3/cluster"
)

// IncidentVerdict 详情顶上那句结论：用哪个模板、填什么。判断都在这里，页面只按 Template / Suffix 取模板填空
type IncidentVerdict struct {
	// Template none（没有本地异常信号）/ legacy（改版前的事件）/ workload_unavailable / workload_unavailable_no_percent /
	// single（只有一个成员）/ all_members / some_members
	Template string `json:"template"`
	Signal   string `json:"signal,omitempty"` // 主证据的信号（single / all_members / some_members）
	Reason   string `json:"reason,omitempty"` // 主证据的原因码；没有为空
	Affected int    `json:"affected"`
	Total    int    `json:"total"`
	// MemberNoun 成员怎么叫：pod（主体是工作负载，成员是它的 Pod）/ member
	MemberNoun string `json:"memberNoun,omitempty"`
	// Percent workload_unavailable 的不可用比例，或补充句 unavailable_percent 的比例；不适用为 nil
	Percent *int `json:"percent"`
	// Suffix 补充半句：no_available_replicas（一个可用副本都没有）/ unavailable_percent / 空串
	Suffix string `json:"suffix,omitempty"`
}

// 结论模板与补充句
const (
	VerdictNone                         = "none"
	VerdictLegacy                       = "legacy"
	VerdictWorkloadUnavailable          = "workload_unavailable"
	VerdictWorkloadUnavailableNoPercent = "workload_unavailable_no_percent"
	VerdictSingle                       = "single"
	VerdictAllMembers                   = "all_members"
	VerdictSomeMembers                  = "some_members"

	VerdictSuffixNoAvailableReplicas = "no_available_replicas"
	VerdictSuffixUnavailablePercent  = "unavailable_percent"
)

// podMemberSubjects 成员是 Pod 的主体类型（工作负载）：结论里按「N 个 Pod」说
var podMemberSubjects = map[string]bool{"deployment": true, "statefulset": true, "daemonset": true, "job": true, "cronjob": true}

// VerdictOf 按主证据、成员数与当前影响数字选结论模板
func VerdictOf(d *IncidentDetail) IncidentVerdict {
	h := d.Headline
	if h == nil {
		if d.EvidenceStatus == EvidenceNotRecorded {
			return IncidentVerdict{Template: VerdictLegacy}
		}
		return IncidentVerdict{Template: VerdictNone}
	}
	if h.Signal == SignalWorkloadUnavailable {
		if p, ok := atoiPercent(h.Reason); ok {
			return IncidentVerdict{Template: VerdictWorkloadUnavailable, Signal: h.Signal, Percent: &p}
		}
		return IncidentVerdict{Template: VerdictWorkloadUnavailableNoPercent, Signal: h.Signal}
	}
	v := IncidentVerdict{Signal: h.Signal, Reason: h.Reason, Affected: h.AffectedMembers, Total: h.TotalMembers, MemberNoun: "member"}
	// 「Job 失败」落在 Job 上，成员是 Job 而不是 Pod
	if podMemberSubjects[d.SubjectType] && h.Signal != SignalJobFailed {
		v.MemberNoun = "pod"
	}
	switch {
	case h.TotalMembers <= 1:
		v.Template = VerdictSingle
	case h.AffectedMembers >= h.TotalMembers:
		v.Template = VerdictAllMembers
	default:
		v.Template = VerdictSomeMembers
	}
	// 主证据是原因（如容器崩溃）时补半句影响：先看当前快照的副本数；对象已删除等拿不到时用证据里记下的不可用比例
	imp := d.Impact
	switch {
	case imp.DesiredReplicas != nil && *imp.DesiredReplicas > 0 && imp.AvailableReplicas != nil && *imp.AvailableReplicas == 0:
		v.Suffix = VerdictSuffixNoAvailableReplicas
	case h.UnavailablePercent != nil && *h.UnavailablePercent >= 100:
		v.Suffix = VerdictSuffixNoAvailableReplicas
	case h.UnavailablePercent != nil && *h.UnavailablePercent > 0:
		v.Suffix, v.Percent = VerdictSuffixUnavailablePercent, h.UnavailablePercent
	}
	return v
}

// atoiPercent 工作负载不可用的取值（整数百分比）
func atoiPercent(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}

// 成员状态的配色分组（IncidentMember.StatusTone）：K8s 原样的状态 → 正常 / 过渡中 / 异常
const (
	MemberToneOK      = "ok"
	MemberTonePending = "pending"
	MemberToneBad     = "bad"
)

var (
	okMemberStatuses      = map[string]bool{"Running": true, "Ready": true, "True": true, "Succeeded": true, "Completed": true, "Complete": true, "Active": true}
	pendingMemberStatuses = map[string]bool{"Pending": true, "ContainerCreating": true, "PodInitializing": true, cluster.PodStatusTerminating: true}
)

// MemberStatusTone 成员状态的配色分组；不在快照里的成员为空串
func MemberStatusTone(present bool, status string) string {
	switch {
	case !present || status == "": // 服务等类型快照里没有状态
		return ""
	case okMemberStatuses[status]:
		return MemberToneOK
	case pendingMemberStatuses[status]:
		return MemberTonePending
	}
	return MemberToneBad
}
