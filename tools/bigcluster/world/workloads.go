package world

import (
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func templateHash(o *workload, revision int) string {
	return hexOf(10, 46, o.index, revision)
}

func replicaSetName(o *workload, revision int) string {
	return o.name + "-" + templateHash(o, revision)
}

// meta 对象的元数据：标签、整份清单副本以外的常见注解、一条 managedFields
func (w *World) meta(space int, namespace, name string, index int, labels map[string]string, body any) metav1.ObjectMeta {
	created := metav1.NewTime(w.born.Add(time.Duration(index) * time.Second))
	return metav1.ObjectMeta{Name: name, Namespace: namespace, UID: types.UID(uid(space, index, 0)), ResourceVersion: fmt.Sprint(200000 + index), Generation: 7, CreationTimestamp: created, Labels: labels,
		Annotations: map[string]string{"meta.helm.sh/release-name": name, "meta.helm.sh/release-namespace": namespace},
		ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "helm", Operation: metav1.ManagedFieldsOperationUpdate, APIVersion: "v1", Time: &created, FieldsType: "FieldsV1",
			FieldsV1: w.fieldsOf(fmt.Sprintf("%d/%s/%s", space, namespace, name), map[string]any{"metadata": map[string]any{"labels": labels}, "spec": body})}}}
}

func (w *World) byKind(kind string) (out []*workload) {
	for i := range w.workloads {
		if w.workloads[i].kind == kind {
			out = append(out, &w.workloads[i])
		}
	}
	return out
}

// Deployments 全部 Deployment
func (w *World) Deployments() (out []*appsv1.Deployment) {
	for _, o := range w.byKind("Deployment") {
		n := int32(o.replicas)
		spec := appsv1.DeploymentSpec{Replicas: &n, Selector: &metav1.LabelSelector{MatchLabels: o.selector()}, Template: o.template(), RevisionHistoryLimit: ptr(int32(10)), ProgressDeadlineSeconds: ptr(int32(600)),
			Strategy: appsv1.DeploymentStrategy{Type: appsv1.RollingUpdateDeploymentStrategyType, RollingUpdate: &appsv1.RollingUpdateDeployment{MaxSurge: ptr(intstr.FromString("25%")), MaxUnavailable: ptr(intstr.FromString("25%"))}}}
		d := &appsv1.Deployment{ObjectMeta: w.meta(2, o.namespace, o.name, o.index, o.labels(), spec), Spec: spec}
		d.Annotations["deployment.kubernetes.io/revision"] = "7"
		d.Status = appsv1.DeploymentStatus{ObservedGeneration: 7, Replicas: n, UpdatedReplicas: n, ReadyReplicas: n, AvailableReplicas: n, Conditions: []appsv1.DeploymentCondition{
			{Type: appsv1.DeploymentAvailable, Status: corev1.ConditionTrue, Reason: "MinimumReplicasAvailable", Message: "Deployment has minimum availability.", LastUpdateTime: d.CreationTimestamp, LastTransitionTime: d.CreationTimestamp},
			{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionTrue, Reason: "NewReplicaSetAvailable", Message: fmt.Sprintf("ReplicaSet %q has successfully progressed.", replicaSetName(o, 0)), LastUpdateTime: d.CreationTimestamp, LastTransitionTime: d.CreationTimestamp}}}
		out = append(out, d)
	}
	return out
}

// ReplicaSets 每个 Deployment 现在的一个加上留着的旧的（0 个副本）
func (w *World) ReplicaSets() (out []*appsv1.ReplicaSet) {
	for _, o := range w.byKind("Deployment") {
		for revision := range w.Size.OldReplicaSets + 1 {
			n := int32(0)
			if revision == 0 {
				n = int32(o.replicas)
			}
			spec := appsv1.ReplicaSetSpec{Replicas: &n, Selector: &metav1.LabelSelector{MatchLabels: o.selector()}, Template: o.template()}
			spec.Template.Labels["pod-template-hash"] = templateHash(o, revision)
			rs := &appsv1.ReplicaSet{ObjectMeta: w.meta(3, o.namespace, replicaSetName(o, revision), o.index*16+revision, spec.Template.Labels, spec), Spec: spec,
				Status: appsv1.ReplicaSetStatus{Replicas: n, FullyLabeledReplicas: n, ReadyReplicas: n, AvailableReplicas: n, ObservedGeneration: 1}}
			rs.Annotations = map[string]string{"deployment.kubernetes.io/desired-replicas": fmt.Sprint(o.replicas), "deployment.kubernetes.io/max-replicas": fmt.Sprint(o.replicas + 1), "deployment.kubernetes.io/revision": fmt.Sprint(7 - revision)}
			rs.OwnerReferences = []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: o.name, UID: types.UID(uid(2, o.index, 0)), Controller: ptr(true), BlockOwnerDeletion: ptr(true)}}
			out = append(out, rs)
		}
	}
	return out
}

// StatefulSets 全部 StatefulSet
func (w *World) StatefulSets() (out []*appsv1.StatefulSet) {
	for _, o := range w.byKind("StatefulSet") {
		n := int32(o.replicas)
		spec := appsv1.StatefulSetSpec{Replicas: &n, ServiceName: o.name, Selector: &metav1.LabelSelector{MatchLabels: o.selector()}, Template: o.template(), PodManagementPolicy: appsv1.OrderedReadyPodManagement}
		out = append(out, &appsv1.StatefulSet{ObjectMeta: w.meta(2, o.namespace, o.name, o.index, o.labels(), spec), Spec: spec,
			Status: appsv1.StatefulSetStatus{ObservedGeneration: 7, Replicas: n, ReadyReplicas: n, CurrentReplicas: n, UpdatedReplicas: n, AvailableReplicas: n, CurrentRevision: o.name + "-6d9f", UpdateRevision: o.name + "-6d9f"}})
	}
	return out
}

// DaemonSets 每个节点一个的那几种
func (w *World) DaemonSets() (out []*appsv1.DaemonSet) {
	for _, o := range w.byKind("DaemonSet") {
		n := int32(o.replicas)
		spec := appsv1.DaemonSetSpec{Selector: &metav1.LabelSelector{MatchLabels: o.selector()}, Template: o.template()}
		out = append(out, &appsv1.DaemonSet{ObjectMeta: w.meta(2, o.namespace, o.name, o.index, o.labels(), spec), Spec: spec,
			Status: appsv1.DaemonSetStatus{ObservedGeneration: 7, DesiredNumberScheduled: n, CurrentNumberScheduled: n, NumberReady: n, UpdatedNumberScheduled: n, NumberAvailable: n}})
	}
	return out
}

// CronJobs 每 20 个工作负载一个，每个留着最近 4 次的 Job
func (w *World) CronJobs() (cronJobs []*batchv1.CronJob, jobs []*batchv1.Job) {
	for i, o := range w.byKind("Deployment") {
		if i%20 != 0 {
			continue
		}
		name := o.name + "-cleanup"
		job := batchv1.JobSpec{BackoffLimit: ptr(int32(3)), Template: o.template()}
		job.Template.Spec.RestartPolicy = corev1.RestartPolicyNever
		spec := batchv1.CronJobSpec{Schedule: "*/15 * * * *", ConcurrencyPolicy: batchv1.ForbidConcurrent, JobTemplate: batchv1.JobTemplateSpec{Spec: job}}
		cj := &batchv1.CronJob{ObjectMeta: w.meta(4, o.namespace, name, i, o.labels(), spec), Spec: spec}
		cj.Status = batchv1.CronJobStatus{LastScheduleTime: &cj.CreationTimestamp, LastSuccessfulTime: &cj.CreationTimestamp}
		cronJobs = append(cronJobs, cj)
		for run := range 4 {
			j := &batchv1.Job{ObjectMeta: w.meta(5, o.namespace, fmt.Sprintf("%s-%d", name, 29000000+run*15), i*8+run, o.labels(), job), Spec: job}
			j.OwnerReferences = []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "CronJob", Name: name, UID: cj.UID, Controller: ptr(true)}}
			done := metav1.NewTime(j.CreationTimestamp.Add(40 * time.Second))
			j.Status = batchv1.JobStatus{Succeeded: 1, StartTime: &j.CreationTimestamp, CompletionTime: &done, Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: done}}}
			jobs = append(jobs, j)
		}
	}
	return cronJobs, jobs
}

// HPAs 每 5 个 Deployment 一个
func (w *World) HPAs() (out []*autoscalingv2.HorizontalPodAutoscaler) {
	for i, o := range w.byKind("Deployment") {
		if i%5 != 0 {
			continue
		}
		spec := autoscalingv2.HorizontalPodAutoscalerSpec{ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{APIVersion: "apps/v1", Kind: "Deployment", Name: o.name}, MinReplicas: ptr(int32(1)), MaxReplicas: 20,
			Metrics: []autoscalingv2.MetricSpec{{Type: autoscalingv2.ResourceMetricSourceType, Resource: &autoscalingv2.ResourceMetricSource{Name: corev1.ResourceCPU, Target: autoscalingv2.MetricTarget{Type: autoscalingv2.UtilizationMetricType, AverageUtilization: ptr(int32(70))}}}}}
		out = append(out, &autoscalingv2.HorizontalPodAutoscaler{ObjectMeta: w.meta(6, o.namespace, o.name, i, o.labels(), spec), Spec: spec,
			Status: autoscalingv2.HorizontalPodAutoscalerStatus{CurrentReplicas: int32(o.replicas), DesiredReplicas: int32(o.replicas)}})
	}
	return out
}
