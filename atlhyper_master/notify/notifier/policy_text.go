// atlhyper_master_v2/notifier/policy_text.go
// 这起事件适用的通知策略写成给人读的几行（起草复盘时交给模型：哪些变化本来就不发，不算通知慢）
package notifier

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/pipeline"
	"AtlHyper/atlhyper_master/notify/notifier/routing"
	"AtlHyper/atlhyper_master/notify/notifier/source"
	"AtlHyper/atlhyper_master/notify/notifier/template"
	"AtlHyper/atlhyper_master/store/database"
)

// DescribeIncidentPolicy 按当前的策略、规则与接收人，说明这个集群、这个严重度的事件哪些变化会发通知、什么时候发
func (m *Manager) DescribeIncidentPolicy(ctx context.Context, clusterID, severity string) ([]string, error) {
	policy, err := m.settings.Policy.Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取通知策略: %w", err)
	}
	rules, err := m.settings.Rules.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取通知规则: %w", err)
	}
	receivers, err := m.settings.Receivers.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取接收人: %w", err)
	}
	level, known := alert.ParseSeverity(severity)
	if !known {
		level = alert.SeverityLow // 与事件告警同一个兜底（认不出的按最低档发）
	}
	decision := routing.Route(policy, rules, receivers, routing.Target{ClusterID: clusterID, Source: alert.SourceIncident, Severity: level})
	return incidentPolicyText(policy, decision, level), nil
}

// incidentPolicyText 各种变化发不发（source.IncidentPolicyLines）+ 这起事件的路由结果（门槛、规则、等多久）+ 源头覆盖
func incidentPolicyText(policy *database.NotifyPolicy, decision routing.Decision, level alert.Severity) []string {
	lines := source.IncidentPolicyLines(policy)
	if decision.BelowMinSeverity {
		lines = append(lines, fmt.Sprintf("这起事件的严重度（%s）低于默认策略的门槛（%s）：上面会发的也都不发",
			template.SeverityText(level), template.SeverityText(alert.Severity(policy.MinSeverity))))
	}
	if decision.Rule != nil {
		lines = append(lines, fmt.Sprintf("这起事件命中通知规则「%s」，等多久按这条规则", decision.Rule.Name))
	}
	lines = append(lines, fmt.Sprintf("会发的变化先等 %s 再发（分组等待，同一时段的合成一条）；同一分组 %s 内刚发过的，等满这个间隔再发",
		durationText(decision.Timing.GroupWait), durationText(decision.Timing.GroupInterval)))
	return append(lines, pipeline.RootCoverPolicy)
}

// durationText 「30 秒」「5 分钟」「1 小时 30 分钟」
func durationText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	case d < time.Hour:
		if d%time.Minute == 0 {
			return fmt.Sprintf("%d 分钟", int(d.Minutes()))
		}
		return fmt.Sprintf("%d 分 %d 秒", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%d 小时 %d 分钟", int(d.Hours()), int(d.Minutes())%60)
	}
}
