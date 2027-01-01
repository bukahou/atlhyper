package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

func crashed(reason string) aiops.HappenedRecord {
	return aiops.HappenedRecord{Latest: &aiops.Happened{Problem: &aiops.IncidentProblem{Signal: aiops.SignalContainerCrash, Reason: reason}}}
}

// 各处的毛病照事件记着的写：一样的说多半是同一个原因，不一样的说也可能是碰巧；还没到该告诉人的也算一处
func TestParties_TroublesFromIncidents(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.gathered("a", together, "a", "b", "c", "d")
	for id, reason := range map[string]string{"a": "NotReady", "b": "NotReady", "c": "ImagePullBackOff", "d": "NotReady"} {
		h.setIncidentState(id, "incident")
		h.setIncidentHappened(id, crashed(reason))
	}
	for _, id := range []string{"a", "b", "c"} {
		h.submit(deploymentAlert(id, alert.SeverityHigh))
	}
	h.settleGroup()
	if m := h.wantSent(1)[0]; !strings.Contains(m.subject, "4 个应用同一分钟一起坏了 · a、b、d 没就绪，c 拉不到镜像；毛病不一样，可能是同一个原因，也可能是碰巧") ||
		!strings.Contains(m.body, "Deployment shop/a、Deployment shop/b、Deployment shop/d 没就绪，Deployment shop/c 拉不到镜像") {
		t.Errorf("%s\n%s", m.subject, m.body)
	}
	h.setIncidentHappened("c", crashed("NotReady"))
	h.advance(time.Minute)
	if got := h.storedAlert(alert.CoGroupFingerprint("a")).Summary; !strings.Contains(got, "a、b、c、d 没就绪；多半是同一个原因") {
		t.Errorf("毛病变成一样的了：%s", got)
	}
}

// 第三处先只看得到入口打不开：写上背后坏的是哪个应用。它自己的那一起晚一会儿才来，已经写到过，不再补说，也不多算一处
func TestParties_EntryNamesWhatIsBehind(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.gathered("a", together, "a", "b", "web")
	behind := probeAlert("web", alert.SeverityCritical)
	behind.Say(alert.SummaryFacts{Code: alert.SummaryDetector, Detector: &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "web.example.com", Value: 3}, Behind: &aiops.EntryBehind{Subject: "shop/deployment/elm", Desired: 1}})
	h.submit(behind)
	for _, id := range []string{"a", "b"} {
		h.submit(deploymentAlert(id, alert.SeverityHigh))
	}
	h.settleGroup()
	if m := h.wantSent(1)[0]; !strings.Contains(m.subject, "3 个应用同一分钟一起坏了 · ") || !strings.Contains(m.subject, "elm 没就绪") || !strings.Contains(m.subject, "web.example.com 从外面打不开") {
		t.Errorf("%s", m.subject)
	}
	h.gathered("a", together, "elm")
	h.submit(deploymentAlert("elm", alert.SeverityHigh))
	for range 7 {
		h.advance(time.Minute)
	}
	h.wantSent(1)
	if got := h.storedAlert(alert.CoGroupFingerprint("a")).Details[alert.DetailCoGroupSize]; got != "3" {
		t.Errorf("一共 %s 处，该是 3 处", got)
	}
}

// 共同的数据库：写它的调用失败多少、平时多少，连累几个；数从代表那一起记着的取
func TestParties_SharedDatabase(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.gathered("a", cogroup.OneCauseRule(model.CoGroupKindDependency, &aiops.SharedObject{Kind: aiops.SharedDatabase, Name: "mysql:orders"}), "a", "b")
	stored, err := (&aiops.DependencyBlame{Kind: aiops.SharedDatabase, Name: "mysql:orders", Failing: true, NowErrorPct: 55.2, Callers: 2, Worse: 2}).Stored()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		h.setIncidentState(id, "incident")
		h.setIncidentBlamed(id, stored)
		h.submit(deploymentAlert(id, alert.SeverityHigh))
	}
	h.settleGroup()
	if m := h.wantSent(1)[0]; !strings.Contains(m.subject, "数据库 mysql:orders 出错，连累 2 个服务 · 55% 的调用失败，平时 0%；a、b") {
		t.Errorf("%s", m.subject)
	}
	if d := h.deliveries(alert.CoGroupFingerprint("a")); len(d) != 1 || d[0].TitleParams["how"] != alert.CoGroupHowFailing || d[0].TitleParams["count"] != "2" {
		t.Errorf("送达记录：%+v", d)
	}
}
