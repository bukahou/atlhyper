package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

// addWindow 从 from 到 to（相对 testStart）的一次性维护时段
func (h *harness) addWindow(namespace string, from, to time.Duration) {
	h.t.Helper()
	start, end := testStart.Add(from), testStart.Add(to)
	if err := h.db.MaintenanceWindows.Create(context.Background(), &database.MaintenanceWindow{Name: "换交换机", Namespace: namespace,
		Kind: database.MaintenanceOnce, StartsAt: &start, EndsAt: &end, Enabled: true, CreatedBy: "admin"}, 10); err != nil {
		h.t.Fatal(err)
	}
}

func k8sEventAlert(namespace string) alert.Alert {
	return alert.Alert{Fingerprint: alert.K8sEventFingerprint("prod", "Pod", namespace, "api-1", "BackOff"), Source: alert.SourceK8sEvent, ClusterID: "prod",
		Severity: alert.SeverityLow, Status: alert.StatusFiring, Kind: alert.KindFiring, Title: "Pod " + namespace + "/api-1 BackOff",
		Labels: map[string]string{alert.LabelNamespace: namespace, alert.LabelSubject: namespace + "/pod/api-1"}}
}

// 集群失联发生在维护时段里：不发；时段结束时还没回来的按新告警发一次，已经回来的什么都不发
func TestMaintenance_HeartbeatHeldUntilWindowEnds(t *testing.T) {
	for _, back := range []bool{false, true} {
		h := newHarness(t)
		h.addReceiver("值班频道")
		h.addWindow("", -time.Minute, time.Hour)
		h.submit(heartbeatAlert("prod"))
		h.advance(groupWait)
		h.wantSent(0)
		if stored := h.storedAlert("heartbeat:prod"); stored.SuppressedBy != SuppressedByMaintenanceWindow || stored.Status != "firing" {
			t.Errorf("照常落库、写着被什么压住：%+v", stored)
		}
		h.restart() // 重启也接着压
		h.advance(groupWait)
		h.wantSent(0)
		if back {
			h.submit(resolved(heartbeatAlert("prod")))
		}
		h.advance(time.Hour)
		h.advance(groupWait)
		if back {
			h.wantSent(0)
			continue
		}
		if messages := h.wantSent(1); !strings.Contains(messages[0].body, "Station 离线") || !strings.Contains(messages[0].body, "触发") {
			t.Errorf("时段结束还没回来：按新告警发，得到 %+v", messages[0])
		}
		h.advance(groupInterval)
		h.wantSent(1)
	}
}

// 监控数据在维护时段里才断的：与集群失联一样先不发；Agent 已经失联时也不为它多发一条
func TestTelemetryGap_HeldLikeHeartbeat(t *testing.T) {
	gap := alert.Alert{Fingerprint: alert.TelemetryGapFingerprint("prod"), Source: alert.SourceTelemetry, ClusterID: "prod", Severity: alert.SeverityHigh,
		Status: alert.StatusFiring, Kind: alert.KindFiring, Title: "监控数据断了"}
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.addWindow("", -time.Minute, time.Hour)
	h.submit(gap)
	h.advance(groupWait)
	h.wantSent(0)
	if stored := h.storedAlert("telemetry:prod"); stored.SuppressedBy != SuppressedByMaintenanceWindow {
		t.Errorf("时段里才断的先压着：%+v", stored)
	}

	h = newHarness(t)
	h.addReceiver("值班频道")
	h.submit(heartbeatAlert("prod"))
	h.advance(groupWait)
	h.wantSent(1)
	h.submit(gap)
	h.advance(groupWait)
	h.wantSent(1) // 还是失联那一条
	if stored := h.storedAlert("telemetry:prod"); stored.SuppressedBy != SuppressedByClusterOffline {
		t.Errorf("Agent 失联着：失联那一条已经说了，%+v", stored)
	}
}

// 时段开始前就失联的不受影响：照常通知，时段里的重复提醒也照发
func TestMaintenance_HeartbeatLostBeforeWindow(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.addWindow("", time.Minute, 24*time.Hour)
	h.submit(heartbeatAlert("prod"))
	h.advance(groupWait)
	h.wantSent(1)
	h.advance(repeatEvery)
	h.advance(groupWait)
	h.wantSent(2)
	if stored := h.storedAlert("heartbeat:prod"); stored.SuppressedBy != "" {
		t.Errorf("时段前就有的不压：%+v", stored)
	}
}

// K8s 事件的告警：时段里新出的不发，结束时还在的才发；限定了命名空间的时段不压别的命名空间，也压不住整个集群失联
func TestMaintenance_K8sEventsByScope(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setPolicy(func(p *database.NotifyPolicy) { p.K8sEventAlertsEnabled, p.MinSeverity = true, "low" })
	h.addWindow("shop", -time.Minute, time.Hour)
	h.submit(k8sEventAlert("shop"))
	h.submit(k8sEventAlert("pay"))
	h.advance(groupWait)
	if messages := h.wantSent(1); !strings.Contains(messages[0].body, "pay/api-1") || strings.Contains(messages[0].body, "shop/api-1") {
		t.Fatalf("只发不在范围里的：%+v", messages[0])
	}
	h.submit(heartbeatAlert("test"))
	h.advance(groupWait)
	h.wantSent(2)
	h.advance(time.Hour)
	h.advance(groupWait)
	if messages := h.wantSent(3); !strings.Contains(messages[2].body, "shop/api-1") {
		t.Errorf("时段结束还在：按新告警发，得到 %+v", messages[2])
	}
}

// 事件的告警不归这里压（由事件自己的计划内标记管）：时段里照常发；集群失联被时段压住时，也不间接把事件的告警压掉
func TestMaintenance_NeverHoldsIncidents(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.addWindow("", -time.Minute, time.Hour)
	h.submit(heartbeatAlert("prod"))
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	if messages := h.wantSent(1); !strings.Contains(messages[0].subject, "[prod]") {
		t.Errorf("事件照常通知：%+v", messages[0])
	}
	h.wantDeliveries("incident:api", "firing/success")
	h.wantDeliveries("heartbeat:prod")
}

type brokenWindows struct{}

func (brokenWindows) List(context.Context) ([]*database.MaintenanceWindow, error) {
	return nil, errors.New("读库失败")
}

// 维护时段读不出来：当没有时段，照常发；别的通知也不耽误
func TestMaintenance_ReadFailureStillNotifies(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.addWindow("", -time.Minute, time.Hour)
	h.p.repos.Windows = brokenWindows{}
	h.submit(heartbeatAlert("prod"))
	h.advance(groupWait)
	h.wantSent(1)
}
