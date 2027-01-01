package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/store/database"
)

// 同一个对象上已经有一起开着时，替得了新过线的这一条说的才并进去；一直开着的轻事、说的是别的事的挡不住它
func TestOpenHost_SpeaksFor(t *testing.T) {
	since := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
	host := func(metric, sev string, ago time.Duration, state aiops.EntityState, signal string) openHost {
		inc := &aiops.Incident{ID: "inc-host", State: state, Severity: sev, StartedAt: since.Add(-ago)}
		if signal != "" {
			inc.What = &aiops.IncidentWhat{Signal: signal}
		}
		return openHost{Incident: inc, metric: metric}
	}
	failing := func(percent float64) openHost {
		h := host("", severity.High, 5*time.Hour, aiops.StateIncident, aiops.SignalAPMErrors)
		h.What.Kind, h.What.Number = aiops.WhatFailing, &aiops.WhatNumber{Now: &percent}
		return h
	}
	low := host("", severity.Low, 5*time.Minute, aiops.StateWarning, "")
	under := func(h openHost, what *aiops.IncidentWhat) openHost {
		h.root = &aiops.Incident{What: what}
		return h
	}
	const failures, latency, errors = "probe.consecutive_failures", "service.p95", "service.error_rate"
	for _, c := range []struct {
		name        string
		host        openHost
		metric, sev string
		value       float64
		want        bool
	}{
		{"证书快到期开着，打不开了", host(metricCertDaysLeft, severity.Medium, 72*time.Hour, aiops.StateIncident, ""), failures, severity.Critical, 3, false},
		{"证书快到期刚开，别的条件过线", host(metricCertDaysLeft, severity.Medium, time.Minute, aiops.StateIncident, ""), latency, severity.Medium, 3, false},
		{"用户自己写的打不开条件一直开着：说的就是这件事", host(failures, severity.Medium, 5*time.Hour, aiops.StateIncident, ""), failures, severity.Critical, 3, true},
		{"系统发现的错误率事件开了很久，用户的错误率条件过线：说的就是这件事", host("", severity.Medium, 5*time.Hour, aiops.StateIncident, aiops.SignalAPMErrors), errors, severity.High, 3, true},
		{"系统发现的刚开、不比它轻", host("", severity.High, 3*time.Minute, aiops.StateWarning, aiops.SignalAPMLatency), errors, severity.High, 3, true},
		{"系统发现的刚开、比它轻", host("", severity.Medium, 3*time.Minute, aiops.StateIncident, aiops.SignalAPMLatency), errors, severity.High, 3, false},
		{"一样重，可是几小时前就开着、说的是别的事", host(latency, severity.High, 5*time.Hour, aiops.StateIncident, ""), errors, severity.High, 3, false},
		{"开了二十分钟还没到要告诉人的程度", host("", severity.High, 20*time.Minute, aiops.StateWarning, aiops.SignalAPMLatency), latency + "x", severity.High, 3, false},
		{"说了三成请求失败，从外面连着三次没打开：碰巧也会", failing(30), failures, severity.Critical, 3, true},
		{"说了三成请求失败，连着十次没打开", failing(30), failures, severity.Critical, 10, false},
		{"说了一成三的请求失败，开了五个小时：连着五次也是碰巧", failing(13), failures, severity.Critical, 5, true},
		{"说了一成三的请求失败，连着七次没打开", failing(13), failures, severity.Critical, 7, false},
		{"说了百分之二的请求失败，连着三次没打开", failing(2), failures, severity.Critical, 3, false},
		{"说了八成请求失败，一直打不开", failing(80), failures, severity.Critical, 10, true},
		{"它自己没什么，归到的源头副本全断了", under(low, &aiops.IncidentWhat{Replicas: &aiops.WhatReplicas{Desired: 3, Down: 3}}), failures, severity.Critical, 3, true},
		{"它自己没什么，归到的源头只断了一个副本", under(low, &aiops.IncidentWhat{Replicas: &aiops.WhatReplicas{Desired: 3, Down: 1}}), failures, severity.Critical, 3, false},
		{"它自己没什么，也没归到谁下面：没到要说的程度的挡不住", low, failures, severity.Critical, 3, false},
	} {
		if got := c.host.speaksFor(claim{c.metric, c.sev, c.value, since}, since); got != c.want {
			t.Errorf("%s：得 %v，该 %v", c.name, got, c.want)
		}
	}
}

// 用户的一条条件一直开着，同一个服务上另一条过线：照样自己开、自己通知；并进去之后回到过线内一下的，不因此另开
func TestService_OpenConditionDoesNotHideAnother(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	slow := errorRateInput(0)
	slow.Name, slow.Metric, slow.Threshold = "慢", "service.p95", ptr(9e9)
	cond, err := h.svc.Create(ctx, slow, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Create(ctx, errorRateInput(0), "alice"); err != nil {
		t.Fatal(err)
	}
	h.sink.open = []*aiops.Incident{{ID: "inc-slow", ClusterID: "c1", State: aiops.StateIncident, Subject: "shop/service/checkout", Severity: severity.Critical,
		Source: database.IncidentSourceCondition, ConditionID: cond.ID, StartedAt: h.clock.Add(-6 * time.Hour)}}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 2 || k[0] != aiops.TransitionCreated || h.sink.transitions[0].Condition.Metric != "service.error_rate" {
		t.Fatalf("另一条过线自己开：%v", k)
	}

	h = newHarness(t)
	if _, err := h.svc.Create(ctx, errorRateInput(0), "alice"); err != nil {
		t.Fatal(err)
	}
	h.sink.open = []*aiops.Incident{{ID: "inc-host", ClusterID: "c1", State: aiops.StateIncident, Subject: "shop/service/checkout", Severity: severity.Critical, StartedAt: h.clock}}
	for _, rate := range []float64{8, 1, 8} { // 一起坏的；半小时后回到线内一下，又过线
		h.snaps.snap = snapWith(rate)
		h.advance(0)
		h.advance(time.Minute)
		if rate == 8 {
			h.advance(28 * time.Minute)
		}
	}
	if k := h.sink.kinds(); len(k) != 1 || k[0] != aiops.TransitionConditionMatched {
		t.Errorf("并进去的照旧挂着：%v", k)
	}
}

// 证书过期打不开：写出原因；不是证书的不写
func TestBuiltin_UnreachableSaysCertExpired(t *testing.T) {
	expired := down(3)
	expired.LastErrorType, expired.CertKnown, expired.CertExpiring = "cert_expired", true, true
	h, _, _ := builtinHarness(t, expired)
	h.advance(0)
	var reason string
	for _, tr := range h.sink.transitions {
		if tr.Detector != nil && tr.Detector.Key == string(model.DetectorProbeUnreachable) {
			reason = tr.Detector.Reason
		}
	}
	if reason != "cert_expired" {
		t.Errorf("该写证书过期：%q", reason)
	}
	refused := down(3)
	refused.LastErrorType = "connect"
	h, _, _ = builtinHarness(t, refused)
	h.advance(0)
	if got := h.sink.transitions[0].Detector.Reason; got != "" {
		t.Errorf("连不上不是证书的事：%q", got)
	}
}
