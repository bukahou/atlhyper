// atlhyper_master_v2/aiops/subject/resolver.go
// 主体解析与聚合：状态机与事件以「主体」为单位，有上级工作负载的 Pod 归到工作负载
package subject

import (
	"sort"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 主体类型（主体键 "<ns>/<类型>/<名字>" 的中间一段）；其余实体的主体是自身，类型即实体类型
const (
	TypeDeployment  = "deployment"
	TypeStatefulSet = "statefulset"
	TypeDaemonSet   = "daemonset"
	TypeCronJob     = "cronjob"
	TypeJob         = "job"
)

// namespacedName 命名空间内的对象名，用作上级查找的键
type namespacedName struct {
	namespace string
	name      string
}

// ResolveSubjects 从快照得出「实体键 → 主体键」；不在返回值里的实体，主体就是它自己。
//
// Pod 与 Job 会归到别的主体：
//   - 上级是 ReplicaSet 且该 ReplicaSet 属于某个 Deployment → Deployment
//   - 上级是 StatefulSet / DaemonSet → 该工作负载
//   - 上级是 Job → 所属 CronJob；Job 没有 CronJob 上级时归到 Job
//   - Job 自己：属于 CronJob 时归到 CronJob；否则主体是它自己
//
// 没有上级、上级在快照里找不到的 Pod 不归并。
func ResolveSubjects(snap *cluster.ClusterSnapshot) map[string]string {
	subjects := make(map[string]string)
	if snap == nil {
		return subjects
	}

	deploymentOfReplicaSet := make(map[namespacedName]string, len(snap.ReplicaSets))
	for i := range snap.ReplicaSets {
		rs := &snap.ReplicaSets[i]
		if rs.OwnerKind == "Deployment" && rs.OwnerName != "" {
			deploymentOfReplicaSet[namespacedName{rs.Namespace, rs.Name}] = rs.OwnerName
		}
	}
	// 值为所属 CronJob 的名字；空串表示 Job 在快照里、但不属于 CronJob
	cronJobOfJob := make(map[namespacedName]string, len(snap.Jobs))
	for i := range snap.Jobs {
		job := &snap.Jobs[i]
		owner := ""
		if job.OwnerKind == "CronJob" {
			owner = job.OwnerName
		}
		cronJobOfJob[namespacedName{job.Namespace, job.Name}] = owner
	}

	// Job 自己（确定性信号「Job 失败」落在 Job 上）：有定时任务的归到定时任务
	for job, cronJob := range cronJobOfJob {
		if cronJob != "" {
			subjects[aiops.EntityKey(job.namespace, TypeJob, job.name)] = aiops.EntityKey(job.namespace, TypeCronJob, cronJob)
		}
	}

	for i := range snap.Pods {
		pod := &snap.Pods[i].Summary
		if pod.OwnerName == "" {
			continue
		}
		namespace := pod.Namespace
		owner := namespacedName{namespace, pod.OwnerName}

		var subjectKey string
		switch pod.OwnerKind {
		case "ReplicaSet":
			if deployment, ok := deploymentOfReplicaSet[owner]; ok {
				subjectKey = aiops.EntityKey(namespace, TypeDeployment, deployment)
			}
		case "StatefulSet":
			subjectKey = aiops.EntityKey(namespace, TypeStatefulSet, pod.OwnerName)
		case "DaemonSet":
			subjectKey = aiops.EntityKey(namespace, TypeDaemonSet, pod.OwnerName)
		case "Job":
			if cronJob, ok := cronJobOfJob[owner]; ok {
				if cronJob != "" {
					subjectKey = aiops.EntityKey(namespace, TypeCronJob, cronJob)
				} else {
					subjectKey = aiops.EntityKey(namespace, TypeJob, pod.OwnerName)
				}
			}
		}
		if subjectKey != "" {
			subjects[aiops.EntityKey(namespace, "pod", pod.Name)] = subjectKey
		}
	}
	return subjects
}

// AggregateBySubject 把实体风险按主体聚合。
//
// 主体的风险取成员中最高的 RFinal，该成员为领头实体（风险相同时取键最小的，结果稳定）。
// 成员全部无风险的主体也在返回值里：状态机靠它判断恢复，并据此知道主体仍然存在。
func AggregateBySubject(entityRisks map[string]*aiops.EntityRisk, subjects map[string]string) map[string]*aiops.SubjectRisk {
	result := make(map[string]*aiops.SubjectRisk)

	for entityKey, risk := range entityRisks {
		if risk == nil {
			continue
		}
		subjectKey, ok := subjects[entityKey]
		if !ok {
			subjectKey = entityKey
		}

		sr := result[subjectKey]
		if sr == nil {
			sr = &aiops.SubjectRisk{SubjectKey: subjectKey}
			result[subjectKey] = sr
		}
		if sr.Lead == nil || ranksBefore(risk, sr.Lead) {
			sr.Lead = risk
			sr.RFinal = risk.RFinal
		}
		if risk.RFinal > 0 {
			sr.Members = append(sr.Members, risk)
		}
	}

	for _, sr := range result {
		sort.Slice(sr.Members, func(i, j int) bool { return ranksBefore(sr.Members[i], sr.Members[j]) })
	}
	return result
}

// ranksBefore 风险高的在前；风险相同按实体键升序
func ranksBefore(a, b *aiops.EntityRisk) bool {
	if a.RFinal != b.RFinal {
		return a.RFinal > b.RFinal
	}
	return a.EntityKey < b.EntityKey
}

// k8sKinds 主体类型 → K8s 的工作负载类型（只有这三类是服务背后的工作负载）
var k8sKinds = map[string]string{TypeDeployment: "Deployment", TypeStatefulSet: "StatefulSet", TypeDaemonSet: "DaemonSet"}

// ObjectKey 主体是 Deployment / StatefulSet / DaemonSet 时它的完整身份「K8s 命名空间/类型/名字」（与 serviceresolve.ServiceTarget.ObjectKey
// 同一格式，用来按服务名对应规则认出主体是哪个服务的）；不是时为空串
func ObjectKey(subjectKey string) string {
	kind, ns, name := WorkloadOf(subjectKey)
	return cluster.ObjectKey(ns, kind, name)
}

// WorkloadOf 主体是 Deployment / StatefulSet / DaemonSet 时它的 K8s 类型、命名空间与名字；不是时为空
func WorkloadOf(subjectKey string) (kind, namespace, name string) {
	ns, typ, n := aiops.SplitEntityKey(subjectKey)
	k, ok := k8sKinds[typ]
	if !ok {
		return "", "", ""
	}
	return k, ns, n
}
