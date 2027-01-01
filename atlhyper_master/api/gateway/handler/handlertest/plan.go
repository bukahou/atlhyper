// Package handlertest 测试用的样例与替身：带全字段的方案、审计记录、人名。几个子目录的测试共用，程序不引用。
package handlertest

import (
	"AtlHyper/atlhyper_master/shared/model"
)

// FullPlan 每个字段都有值的一份方案（改资源额度，正在观察）
func FullPlan() *model.ActionPlan {
	three := int32(3)
	c := model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres",
		Replicas: &three, Image: "postgres:16", Requests: map[string]string{"cpu": "1"}, Limits: map[string]string{"memory": "1Gi"}}
	before := c
	return &model.ActionPlan{ID: "plan-1", ClusterID: "c1", IncidentID: "inc-1", Source: "investigation", ReportID: 7, Title: "调大内存", Rationale: "估算",
		Change: c, Before: &before, Criteria: []model.PlanCriterion{
			{Metric: model.CriterionAvailable, EntityKey: "data/deployment/db", Op: "gte", Value: 1, Source: model.CriterionSourceDefault},
			{Metric: model.CriterionServiceP99, EntityKey: "data/service/db-api", Op: "lte", Value: 260, Source: model.CriterionSourceIncident, Service: "db-api", Baseline: 200, MinSamples: 30},
		},
		WatchSeconds: 600, WatchFrom: model.WatchFromRolloutDone, Reversible: true, Status: model.PlanWatching, CreatedAt: "2026-12-01T05:00:00Z", UpdatedAt: "2026-12-01T05:01:00Z",
		ApprovedBy: "alice", ApprovedAt: "2026-12-01T05:01:00Z",
		Argo: &model.PlanArgo{App: "argocd/data-dev", PolicyKnown: true, AutoSync: true, SelfHeal: true, Blocked: true,
			GitEdits: []model.PlanGitEdit{{Field: "spec.template.spec.containers[name=postgres].resources.limits.memory", Value: "1Gi"}},
			RepoURL:  "https://git.example.com/infra.git", Path: "apps/data/dev"},
		HPA:              &model.PlanHPA{Name: "db-hpa", MinReplicas: 2, MaxReplicas: 8, CurrentReplicas: 3, DesiredReplicas: 3},
		RepositoryChange: &model.PlanRepositoryChange{From: "docker.io/library/postgres", To: "ghcr.io/example/postgres"},
		Impact: &model.PlanImpact{Recreate: 3, PodCPUMilli: 1000, PodMemoryBytes: 1 << 30, Need: 1, Fits: model.FitsNo,
			Room:     []model.PlanNodeRoom{{Node: "n1", CPUFreeMilli: 500, MemoryFreeBytes: 1 << 29, Fits: 0}},
			Short:    []string{"n1"},
			Warnings: []model.Phrase{model.NewPhrase(model.PlanLimitBelowRequest, map[string]any{"key": "memory", "request": "2Gi", "limit": "1Gi"})}},
		Steps: []model.PlanStep{{At: "2026-12-01T05:01:00Z", Status: model.PlanWatching, Actor: "atlhyper", CommandID: "cmd-1", Code: "criteria_met", TakenOver: &model.PlanTakenOver{Kind: model.PlanTakenByWriter, By: "kubectl-edit", At: "2026-12-01T05:01:00Z"},
			Unmet: []model.PlanCriterionResult{{Metric: model.CriterionServiceP99, EntityKey: "shop/service/checkout", Service: "checkout", Op: "lte", Value: 260, Actual: &slowP99, Samples: 500, Outcome: model.PlanUnmetNotMet}}}},
		Evidence:           []model.PlanEvidence{{Key: "oom-kill", Statement: "内存超限", Basis: "最近 1 小时重启 3 次", EntityKey: "data/deployment/db"}},
		PreviousUnverified: []model.PlanUnverified{{PlanID: "plan-old", IncidentID: "inc-0", Source: model.PlanSourceInvestigation, EndedAt: "2026-12-01T00:00:00Z", Reason: model.PlanVerifyResultUnknown}},
		Gaps:               []model.PlanNeedGap{{Need: model.PlanNeedLatestReport, Unverified: true}}, // 只核对形状（待批准的才有）
		ApprovalGaps:       []model.PlanNeedGap{{Need: model.PlanNeedFreshData}, {Need: model.PlanNeedEvidence, Unverified: true}}}
}

// CaptureOnly 只有抓剖析的方案才有的字段（原值里从来没有；别的方案的响应里也没有）
func CaptureOnly(prefix string, change bool) []string {
	out := []string{}
	fields := model.CaptureProfileFields
	for _, f := range fields {
		out = append(out, prefix+"before."+f)
		if change {
			out = append(out, prefix+"change."+f)
		}
	}
	if change {
		out = append(out, prefix+"reason.code", prefix+"reason.params", prefix+"result.profileId", prefix+"result.capturedAt", prefix+"result.kind",
			prefix+"result.pod", prefix+"result.namespace", prefix+"result.service", prefix+"result.environment", prefix+"result.note", prefix+"result.note.code", prefix+"result.note.params", prefix+"result.locked", prefix+"result.expired")
	}
	return out
}

// slowP99 测试数据里没达标的那条条件读到的数
var slowP99 = 2000.0
