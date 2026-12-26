// converter_deployment.go Deployment → cluster.Deployment 与它的发布阶段。

package k8s

import (
	"strings"
	"time"

	"AtlHyper/model_v3/cluster"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

// =============================================================================
// Deployment 转换
// =============================================================================

// ConvertDeployment 转换 K8s Deployment 到 model_v3
func ConvertDeployment(k8sDeploy *appsv1.Deployment) cluster.Deployment {
	age := time.Since(k8sDeploy.CreationTimestamp.Time)
	ageStr := formatDuration(age)

	// 构建 selector 字符串
	selectorStr := ""
	if k8sDeploy.Spec.Selector != nil {
		parts := make([]string, 0, len(k8sDeploy.Spec.Selector.MatchLabels))
		for k, v := range k8sDeploy.Spec.Selector.MatchLabels {
			parts = append(parts, k+"="+v)
		}
		selectorStr = strings.Join(parts, ",")
	}

	replicas := int32(0)
	if k8sDeploy.Spec.Replicas != nil {
		replicas = *k8sDeploy.Spec.Replicas
	}

	deploy := cluster.Deployment{
		Summary: cluster.DeploymentSummary{
			UID:         string(k8sDeploy.UID),
			Generation:  k8sDeploy.Generation,
			Name:        k8sDeploy.Name,
			Namespace:   k8sDeploy.Namespace,
			Strategy:    string(k8sDeploy.Spec.Strategy.Type),
			Replicas:    replicas,
			Updated:     k8sDeploy.Status.UpdatedReplicas,
			Ready:       k8sDeploy.Status.ReadyReplicas,
			Available:   k8sDeploy.Status.AvailableReplicas,
			Unavailable: k8sDeploy.Status.UnavailableReplicas,
			Paused:      k8sDeploy.Spec.Paused,
			CreatedAt:   k8sDeploy.CreationTimestamp.Time,
			Age:         ageStr,
			Selector:    selectorStr,
		},
		Labels:        k8sDeploy.Labels,
		Annotations:   cluster.ReportableAnnotations(k8sDeploy.Annotations),
		FieldManagers: workloadManagersOf(k8sDeploy.ManagedFields),
	}

	// Spec
	deploy.Spec = cluster.DeploymentSpec{
		Replicas:                k8sDeploy.Spec.Replicas,
		MinReadySeconds:         k8sDeploy.Spec.MinReadySeconds,
		RevisionHistoryLimit:    k8sDeploy.Spec.RevisionHistoryLimit,
		ProgressDeadlineSeconds: k8sDeploy.Spec.ProgressDeadlineSeconds,
	}

	// Selector
	if k8sDeploy.Spec.Selector != nil {
		deploy.Spec.Selector = &cluster.LabelSelector{
			MatchLabels: k8sDeploy.Spec.Selector.MatchLabels,
		}
		for _, expr := range k8sDeploy.Spec.Selector.MatchExpressions {
			deploy.Spec.Selector.MatchExpressions = append(deploy.Spec.Selector.MatchExpressions, cluster.LabelExpr{
				Key:      expr.Key,
				Operator: string(expr.Operator),
				Values:   expr.Values,
			})
		}
	}

	// Strategy
	deploy.Spec.Strategy = &cluster.DeploymentStrategy{
		Type: string(k8sDeploy.Spec.Strategy.Type),
	}
	if k8sDeploy.Spec.Strategy.RollingUpdate != nil {
		deploy.Spec.Strategy.RollingUpdate = &cluster.RollingUpdateStrategy{}
		if k8sDeploy.Spec.Strategy.RollingUpdate.MaxUnavailable != nil {
			deploy.Spec.Strategy.RollingUpdate.MaxUnavailable = k8sDeploy.Spec.Strategy.RollingUpdate.MaxUnavailable.String()
		}
		if k8sDeploy.Spec.Strategy.RollingUpdate.MaxSurge != nil {
			deploy.Spec.Strategy.RollingUpdate.MaxSurge = k8sDeploy.Spec.Strategy.RollingUpdate.MaxSurge.String()
		}
	}

	// Status
	deploy.Status = cluster.DeploymentStatus{
		ObservedGeneration:  k8sDeploy.Status.ObservedGeneration,
		Replicas:            k8sDeploy.Status.Replicas,
		UpdatedReplicas:     k8sDeploy.Status.UpdatedReplicas,
		ReadyReplicas:       k8sDeploy.Status.ReadyReplicas,
		AvailableReplicas:   k8sDeploy.Status.AvailableReplicas,
		UnavailableReplicas: k8sDeploy.Status.UnavailableReplicas,
		CollisionCount:      k8sDeploy.Status.CollisionCount,
	}

	// Conditions
	for _, cond := range k8sDeploy.Status.Conditions {
		deploy.Status.Conditions = append(deploy.Status.Conditions, cluster.DeploymentCondition{
			Type:               string(cond.Type),
			Status:             string(cond.Status),
			Reason:             cond.Reason,
			Message:            cond.Message,
			LastUpdateTime:     cond.LastUpdateTime.Time,
			LastTransitionTime: cond.LastTransitionTime.Time,
		})
	}

	// Template
	deploy.Template = convertPodTemplate(&k8sDeploy.Spec.Template.Spec)
	deploy.Template.Labels = k8sDeploy.Spec.Template.Labels
	deploy.Template.Annotations = cluster.ReportableAnnotations(k8sDeploy.Spec.Template.Annotations)

	// Rollout phase
	deploy.Rollout = determineRolloutPhase(k8sDeploy)

	return deploy
}

// determineRolloutPhase 判断 Rollout 阶段
func determineRolloutPhase(deploy *appsv1.Deployment) *cluster.DeploymentRollout {
	rollout := &cluster.DeploymentRollout{
		Phase: "Unknown",
	}

	for _, cond := range deploy.Status.Conditions {
		switch cond.Type {
		case appsv1.DeploymentAvailable:
			if cond.Status == corev1.ConditionTrue {
				rollout.Phase = "Available"
				rollout.Badges = append(rollout.Badges, "Available")
			}
		case appsv1.DeploymentProgressing:
			if cond.Status == corev1.ConditionTrue {
				if rollout.Phase != "Available" {
					rollout.Phase = "Progressing"
				}
				rollout.Badges = append(rollout.Badges, "Progressing")
				rollout.Message = cond.Message
			} else if cond.Reason == "ProgressDeadlineExceeded" {
				rollout.Phase = "Failed"
				rollout.Badges = append(rollout.Badges, "Failed")
				rollout.Message = cond.Message
			}
		case appsv1.DeploymentReplicaFailure:
			if cond.Status == corev1.ConditionTrue {
				rollout.Phase = "Failed"
				rollout.Badges = append(rollout.Badges, "ReplicaFailure")
				rollout.Message = cond.Message
			}
		}
	}

	if deploy.Spec.Paused {
		rollout.Badges = append(rollout.Badges, "Paused")
	}

	return rollout
}
