package aiops

import (
	"fmt"

	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/model_v3/cluster"
)

// WorkloadReplicas 工作负载在快照里的副本数：期望几个、可用几个、已更新到当前版本几个
type WorkloadReplicas struct {
	Desired   int
	Available int
	Updated   int
	// OldServing 正在换版本，旧版本的还在接请求、个数够，坏的都不是在接请求的那一版；NewVersionDown 其中没起来的说得出是起不来，
	// 不是还在启动（stuckrollout.OldVersionServing）
	OldServing     bool `json:",omitempty"`
	NewVersionDown bool `json:",omitempty"`
}

// workloadKinds 主体键里的工作负载类型 → K8s 的类型名（判这一类这一轮采没采到用）
var workloadKinds = map[string]string{"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet"}

// WorkloadReplicasOf 工作负载主体（Deployment / StatefulSet / DaemonSet）在快照里的副本数；不是工作负载、或快照里没有这个对象时 false。
// 不看这一类这一轮采没采到（要看的用 FreshWorkloadReplicas）
func WorkloadReplicasOf(subjectKey string, snap *cluster.ClusterSnapshot) (WorkloadReplicas, bool) {
	if snap == nil {
		return WorkloadReplicas{}, false
	}
	namespace, kind, name := SplitEntityKey(subjectKey)
	switch kind {
	case "deployment":
		for i := range snap.Deployments {
			if s := snap.Deployments[i].Summary; s.Namespace == namespace && s.Name == name {
				return WorkloadReplicas{Desired: int(s.Replicas), Available: int(s.Available), Updated: int(s.Updated)}, true
			}
		}
	case "statefulset":
		for i := range snap.StatefulSets {
			if s := snap.StatefulSets[i].Summary; s.Namespace == namespace && s.Name == name {
				return WorkloadReplicas{Desired: int(s.Replicas), Available: int(s.Available), Updated: int(s.Updated)}, true
			}
		}
	case "daemonset":
		for i := range snap.DaemonSets {
			if s := snap.DaemonSets[i].Summary; s.Namespace == namespace && s.Name == name {
				return WorkloadReplicas{Desired: int(s.DesiredNumberScheduled), Available: int(s.NumberAvailable), Updated: int(s.UpdatedNumberScheduled)}, true
			}
		}
	}
	return WorkloadReplicas{}, false
}

// FreshWorkloadReplicas 同 WorkloadReplicasOf，但只认这一轮真采到的（这一类在 StaleKinds 里 = 沿用上一轮或没采到，返回 false）
func FreshWorkloadReplicas(subjectKey string, snap *cluster.ClusterSnapshot) (WorkloadReplicas, bool) {
	_, kind, _ := SplitEntityKey(subjectKey)
	k8sKind, ok := workloadKinds[kind]
	if !ok || snap == nil || !snap.WorkloadsCollected(k8sKind) {
		return WorkloadReplicas{}, false
	}
	return WorkloadReplicasOf(subjectKey, snap)
}

// 严重度封顶的原因码（页面与通知按码取说法）
const (
	// SeverityCapOldVersionServing 新版本起不来，旧版本还在服务：可用副本够数，坏的是新版本的，或还有副本没更新到当前版本
	SeverityCapOldVersionServing = "old_version_serving"
	// SeverityCapReplicasAvailable 可用副本够数（都已是当前版本）
	SeverityCapReplicasAvailable = "replicas_available"
)

const (
	// ServingCeiling 工作负载的可用副本不少于期望时严重度最高到这一档
	ServingCeiling = severity.High
	// NewVersionCeiling 坏的只是没起来的新版本、旧的都在接、请求也没有变差：没影响到人，最高到这一档
	NewVersionCeiling = severity.Medium
)

// SeverityCap 严重度被封顶：按风险本来该到哪一档、封在哪一档、为什么，与当时的副本数
type SeverityCap struct {
	Reason       string `json:"reason"`
	RiskSeverity string `json:"riskSeverity"`
	Ceiling      string `json:"ceiling"`
	Available    int    `json:"available"`
	Desired      int    `json:"desired"`
}

// Severity 主体这一轮的严重度（按只看新证据的风险映射）；主体是工作负载、这一轮真采到它、期望副本大于 0 且可用副本不少于期望时
// 最高到 ServingCeiling（坏的只是新版本、请求没有变差的到 NewVersionCeiling），封住了（风险本来该到的档更高）时第二个返回值写明。
// 别的情况不封顶。
// 确定全断的（AllDown）至少「高」：风险要过几分钟才涨到，先说「中」再说「高」是同一件事说两遍
func (r *SubjectRisk) Severity() (string, *SeverityCap) {
	bySeverity := SeverityFromRisk(r.BasisRFinal())
	if r.AllDown && severity.Rank(bySeverity) < severity.Rank(severity.High) {
		bySeverity = severity.High
	}
	s, ceiling := r.Serving, ServingCeiling
	if s != nil && s.OldServing && !r.RequestsWorse {
		ceiling = NewVersionCeiling
	}
	if s == nil || s.Desired <= 0 || s.Available < s.Desired || severity.Rank(bySeverity) <= severity.Rank(ceiling) {
		return bySeverity, nil
	}
	reason := SeverityCapReplicasAvailable
	if s.OldServing || s.Updated < s.Desired {
		reason = SeverityCapOldVersionServing
	}
	return ceiling, &SeverityCap{Reason: reason, RiskSeverity: bySeverity, Ceiling: ceiling, Available: s.Available, Desired: s.Desired}
}

// severityCapReasonText 封顶原因码的说法（给模型与日志读；页面按码取中日文）
var severityCapReasonText = map[string]string{
	SeverityCapOldVersionServing: "新版本起不来，旧版本还在服务",
	SeverityCapReplicasAvailable: "可用副本够数",
}

// SeverityCapText 封顶那一条写成一句话（给模型读的时间线）
func SeverityCapText(c *SeverityCap) string {
	reason, ok := severityCapReasonText[c.Reason]
	if !ok {
		reason = c.Reason
	}
	return fmt.Sprintf("风险已到「%s」的程度，严重度停在「%s」：%s（可用 %d / %d）", SeverityLabel(c.RiskSeverity), SeverityLabel(c.Ceiling), reason, c.Available, c.Desired)
}
