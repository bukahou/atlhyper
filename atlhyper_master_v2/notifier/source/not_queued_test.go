package source

import (
	"bytes"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/logger"
	agentmodel "AtlHyper/model_v3/agent"
)

// captureLogs 把全局日志换成 JSON 写进缓冲，测试结束换回默认
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	logger.Init(logger.Config{Level: "debug", Format: "json", Output: &buf})
	t.Cleanup(func() { logger.Init(logger.Config{}) })
	return &buf
}

// warnLines 来源模块写的 WARN 行
func warnLines(buf *bytes.Buffer) []string {
	var out []string
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, `"level":"WARN"`) && strings.Contains(line, `"module":"NotifySource"`) {
			out = append(out, line)
		}
	}
	return out
}

// 队列满时事件变化没进管道：来源这一侧记一条 WARN，写明哪种变化、哪一起事件
func TestIncidentSource_NotQueuedIsLogged(t *testing.T) {
	buf := captureLogs(t)
	submitter := &fakeSubmitter{refuse: true}
	NewIncidentSource(submitter).OnTransition(transition(aiops.TransitionEscalated, nil))
	lines := warnLines(buf)
	if len(lines) != 1 || !strings.Contains(lines[0], `"kind":"escalated"`) || !strings.Contains(lines[0], `"incident":"inc-123"`) ||
		!strings.Contains(lines[0], `"cluster":"prod"`) || !strings.Contains(lines[0], `"subject":"shop/deployment/api"`) {
		t.Errorf("应有一条写明变化与事件的 WARN：%v", lines)
	}

	// 对照：没满时不记
	buf.Reset()
	submitter.refuse = false
	NewIncidentSource(submitter).OnTransition(transition(aiops.TransitionEscalated, nil))
	if lines := warnLines(buf); len(lines) != 0 || len(submitter.deferred) != 1 {
		t.Errorf("入队了就不记：%v，入队 %d", lines, len(submitter.deferred))
	}
}

// K8s 事件的告警没进管道：记告警的指纹与集群，不写事件正文
func TestK8sEventSource_NotQueuedIsLogged(t *testing.T) {
	buf := captureLogs(t)
	events := &fakeEvents{events: []*database.ClusterEvent{backOffEvent(1, sourceNow)}}
	submitter := &fakeSubmitter{refuse: true}
	src := newTestK8sEventSource(events, k8sPolicy(true), &fakeFiringAlerts{}, submitter)
	src.lastSeenID = 0
	src.check()
	lines := warnLines(buf)
	if len(lines) != 1 || !strings.Contains(lines[0], `"fingerprint":"k8s_event:prod:Pod/shop/api-1:BackOff"`) || !strings.Contains(lines[0], `"status":"firing"`) {
		t.Errorf("应有一条写明告警的 WARN：%v", lines)
	}
	if strings.Contains(buf.String(), "Back-off restarting") {
		t.Errorf("不写事件正文：%s", buf.String())
	}
}

// Agent 失联的告警没进管道：记集群
func TestHeartbeatSource_NotQueuedIsLogged(t *testing.T) {
	buf := captureLogs(t)
	stale := agentmodel.AgentInfo{ClusterID: "prod", Status: agentmodel.StatusOnline, LastHeartbeat: sourceNow.Add(-10 * 60 * 1e9)}
	submitter := &fakeSubmitter{refuse: true}
	newTestHeartbeatSource(&fakeAgents{agents: []agentmodel.AgentInfo{stale}}, &fakeFiringAlerts{}, submitter).check()
	lines := warnLines(buf)
	if len(lines) != 1 || !strings.Contains(lines[0], `"source":"heartbeat"`) || !strings.Contains(lines[0], `"cluster":"prod"`) {
		t.Errorf("应有一条写明来源与集群的 WARN：%v", lines)
	}
}
