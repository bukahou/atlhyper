// incident_headline.go 事件详情开头的一句话与影响，给人的与给模型的两种写法。

package aiops

import (
	"fmt"
	"math"
)

// IncidentHeadline 结论那一句话的素材：主证据（分数最高的一条）
type IncidentHeadline struct {
	Signal          string `json:"signal"`
	Reason          string `json:"reason"` // 原因码 / 取值；没有时为空串
	AffectedMembers int    `json:"affectedMembers"`
	TotalMembers    int    `json:"totalMembers"`
	// UnavailablePercent 主证据是「原因」类信号（容器崩溃 / 未就绪 / 重启）且同时有工作负载不可用时，带上不可用比例，
	// 结论写成「N 个 Pod …，工作负载不可用 X%」；否则 nil
	UnavailablePercent *int `json:"unavailablePercent"`
}

// IncidentImpact 影响数字；不适用的项为 nil
type IncidentImpact struct {
	DesiredReplicas   *int `json:"desiredReplicas"`   // 只对 Deployment / StatefulSet / DaemonSet 主体
	AvailableReplicas *int `json:"availableReplicas"` // 同上
	// RestartedPods / RestartsTotal 上一次重启在近 RestartWindowSeconds 内（或时刻不知道）的成员 Pod 几个、它们累计重启几次
	// （与总览简报同一条规则 cluster.Pod.RecentRestart）；没有这样的成员 Pod 时都为 nil（不写这一句）
	RestartedPods        *int `json:"restartedPods"`
	RestartsTotal        *int `json:"restartsTotal"`
	RestartWindowSeconds int  `json:"restartWindowSeconds"`
}

// IncidentImpactForModel 影响数字交给模型的写法：重启次数是这些 Pod 起来以来的总数（窗口内重启了几次没有这个数），
// 字段名与那一句都照这个意思写，免得读成窗口内的次数
type IncidentImpactForModel struct {
	DesiredReplicas       *int   `json:"desiredReplicas"`
	AvailableReplicas     *int   `json:"availableReplicas"`
	RestartedPods         *int   `json:"restartedPods,omitempty"`
	RestartsSincePodStart *int   `json:"restartsSincePodStart,omitempty"`
	RestartWindowSeconds  int    `json:"restartWindowSeconds"`
	Restarts              string `json:"restarts,omitempty"` // 「近 N 小时内重启过的成员 Pod M 个（这些 Pod 起来以来共重启 K 次）」
}

// ForModel 见 IncidentImpactForModel
func (i IncidentImpact) ForModel() IncidentImpactForModel {
	out := IncidentImpactForModel{DesiredReplicas: i.DesiredReplicas, AvailableReplicas: i.AvailableReplicas, RestartWindowSeconds: i.RestartWindowSeconds}
	if i.RestartedPods != nil && i.RestartsTotal != nil {
		out.RestartedPods, out.RestartsSincePodStart = i.RestartedPods, i.RestartsTotal
		hours := int(math.Round(float64(i.RestartWindowSeconds) / 3600))
		out.Restarts = fmt.Sprintf("近 %d 小时内重启过的成员 Pod %d 个（这些 Pod 起来以来共重启 %d 次）", hours, *i.RestartedPods, *i.RestartsTotal)
	}
	return out
}

// ForModel 主证据交给模型的形态：原因码经 ReasonForModel
func (h IncidentHeadline) ForModel() IncidentHeadline {
	h.Reason = ReasonForModel(h.Signal, h.Reason)
	return h
}
