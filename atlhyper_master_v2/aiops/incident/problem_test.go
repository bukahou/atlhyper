package incident

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 通知标题写的「什么问题」：与事件页的主证据同一个判断（原因类信号优先于工作负载不可用）
func TestProblemOf_PrefersCauseOverUnavailable(t *testing.T) {
	risk := &aiops.SubjectRisk{Members: []*aiops.EntityRisk{
		{EntityKey: "shop/deployment/api", RLocal: 0.9, Signals: []aiops.RiskSignal{{Metric: "deployment_impact", Score: 0.9, Detail: "Deployment shop/api 不可用 100%", Reason: "100"}}},
		{EntityKey: "shop/pod/api-1", RLocal: 0.8, Signals: []aiops.RiskSignal{{Metric: "container_anomaly", Score: 0.8, Detail: "容器 app: OOMKilled", Reason: "OOMKilled"}}},
	}}
	got := ProblemOf(risk)
	if got == nil || got.Signal != aiops.SignalContainerCrash || got.Reason != "OOMKilled" {
		t.Errorf("主证据应是容器异常 · OOMKilled，得到 %+v", got)
	}
	if ProblemOf(nil) != nil || ProblemOf(&aiops.SubjectRisk{}) != nil {
		t.Error("没有信号时不写问题")
	}
	only := ProblemOf(&aiops.SubjectRisk{Members: []*aiops.EntityRisk{{EntityKey: "shop/job/backup", RLocal: 0.7,
		Signals: []aiops.RiskSignal{{Metric: "job_failed", Score: 0.7, Reason: "BackoffLimitExceeded"}}}}})
	if only == nil || only.Signal != aiops.SignalJobFailed || only.Reason != "BackoffLimitExceeded" {
		t.Errorf("Job 失败：%+v", only)
	}
}
