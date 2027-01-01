package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// logsAlert 「错误日志激增」那起：主体是日志汇总的虚拟实体
func logsAlert(id string) alert.Alert {
	a := incidentAlert(id, "prod", alert.SeverityMedium)
	a.Title = "_cluster/logs/global 风险异常"
	a.Labels = map[string]string{alert.LabelSubject: "_cluster/logs/global", alert.LabelSubjectType: "logs"}
	return a
}

// runLogsUnderService 服务那起先升级 → 「错误日志激增」那起升级（这时已按服务的错误日志归到服务下）→ 它恢复 → 服务恢复。
// linked = false 时没有这条关联（日志汇总在依赖图里是孤立节点时的样子）
func runLogsUnderService(t *testing.T, linked bool) *harness {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setIncidentState("media", "incident")
	h.submit(incidentAlert("media", "prod", alert.SeverityHigh))
	h.advance(groupWait)

	h.advance(time.Minute)
	if linked {
		h.link("logs", "media", "_cluster/logs/global")
	}
	h.setIncidentState("logs", "incident")
	h.submit(logsAlert("logs"))
	h.advance(groupInterval)

	h.advance(time.Minute)
	h.setIncidentState("logs", "recovery")
	h.submit(resolved(logsAlert("logs")))
	if linked {
		h.link("logs", "", "")
	}
	h.advance(groupInterval)

	h.advance(time.Minute)
	h.setIncidentState("media", "recovery")
	h.submit(resolved(incidentAlert("media", "prod", alert.SeverityHigh)))
	h.advance(groupInterval)
	return h
}

// 「错误日志激增」挂到源头下：4 条变 2 条 —— 只发源头的升级与恢复，恢复那条写出日志激增已一并恢复
func TestLogsSpikeFoldsIntoRoot(t *testing.T) {
	h := runLogsUnderService(t, true)
	messages := h.wantSent(2)
	if !strings.Contains(messages[1].body, "影响对象") || !strings.Contains(messages[1].body, "已一并恢复") {
		t.Errorf("源头恢复那条应写出日志激增已一并恢复: %s", messages[1].body)
	}
	h.wantDeliveries("incident:logs")
}

// 对照：没有关联时四条各发各的
func TestLogsSpikeWithoutLinkSendsFour(t *testing.T) {
	h := runLogsUnderService(t, false)
	h.wantSent(4)
	h.wantDeliveries("incident:logs", "firing/success", "resolved/success")
}
