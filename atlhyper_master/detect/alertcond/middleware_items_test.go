package alertcond

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

type fakeMiddleware struct{ troubles fakeTroubles }

func (f *fakeMiddleware) MiddlewareTroubles() aiops.MachineTroubles { return &f.troubles }

func badCache(sev string, codes ...string) aiops.MachineTrouble {
	m := aiops.NewMiddlewareTrouble("redis/shop/cache")
	for _, code := range codes {
		m.Findings = append(m.Findings, aiops.MiddlewareFact{Code: code, Tone: "warn", Pod: "cache-0"})
	}
	return aiops.MachineTrouble{Detector: aiops.DetectorMiddlewareTrouble, ClusterID: "c1", Kind: aiops.EntityMiddleware, Target: m.ID, Value: len(codes), Severity: sev, Middleware: m}
}

// 一套一件，开在它自己的命名空间里；多一样不另开，变重了再说一次；没有了满十分钟才算好，中间又有的接着算
func TestMiddlewareTrouble_Lifecycle(t *testing.T) {
	h, _, _ := machineHarness(t)
	source := &fakeMiddleware{}
	h.svc.SetMiddleware(source)
	source.troubles.now = []aiops.MachineTrouble{badCache(severity.Medium, "memory_full")}
	h.advance(0)
	tr := h.sink.transitions
	if len(tr) != 2 || tr[1].Kind != aiops.TransitionEscalated || tr[1].SubjectKey != "shop/middleware/redis/cache" || tr[1].Severity != severity.Medium || tr[1].Detector.Middleware.Label != "Redis shop/cache" {
		t.Fatalf("开在它自己的命名空间里：%v %+v", h.sink.kinds(), tr)
	}
	source.troubles.now = []aiops.MachineTrouble{badCache(severity.High, "link_down", "memory_full")}
	h.advance(30 * time.Second)
	h.advance(30 * time.Second)
	if tr = h.sink.transitions; len(tr) != 3 || tr[2].Kind != aiops.TransitionSeverityRaised || tr[2].Severity != severity.High || tr[2].Detector.Middleware.Findings[0].Code != "link_down" {
		t.Fatalf("变重了只再说一次：%v", h.sink.kinds())
	}
	source.troubles = fakeTroubles{blind: true}
	h.advance(20 * time.Minute)
	source.troubles = fakeTroubles{}
	h.advance(30 * time.Second)
	h.advance(8 * time.Minute)
	source.troubles.now = []aiops.MachineTrouble{badCache(severity.Medium, "memory_full")}
	h.advance(30 * time.Second)
	source.troubles.now = nil
	h.advance(30 * time.Second)
	h.advance(8 * time.Minute)
	if tr = h.sink.transitions; len(tr) != 3 {
		t.Fatalf("看不到、没有满十分钟、又有过的都不算好：%v", h.sink.kinds())
	}
	h.advance(2 * time.Minute)
	if tr = h.sink.transitions; len(tr) != 4 || tr[3].Kind != aiops.TransitionRecoveryStarted {
		t.Fatalf("好够了：%v", h.sink.kinds())
	}
}

// 关掉这一项检测时不开新的
func TestMiddlewareTrouble_SwitchedOff(t *testing.T) {
	h, _, gate := machineHarness(t)
	gate.off[model.DetectorMiddlewareTrouble] = true
	h.svc.SetMiddleware(&fakeMiddleware{troubles: fakeTroubles{now: []aiops.MachineTrouble{badCache(severity.High, "link_down")}}})
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 0 {
		t.Fatalf("关着：%v", k)
	}
}
