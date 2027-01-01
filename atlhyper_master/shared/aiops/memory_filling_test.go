package aiops

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/wording"
)

const mib = 1 << 20

func filling() MemoryFilling {
	at := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	curve := MemoryCurve{From: at, StepSeconds: 600}
	for i := range 50 {
		curve.Bytes = append(curve.Bytes, int64(100+i)*mib)
	}
	return MemoryFilling{Pod: "checkout-1", Container: "checkout", Pods: 1, LimitBytes: 1536 * mib, NowBytes: 1300 * mib, PerHourBytes: 5*mib + mib/2,
		Since: at, FullFrom: at.Add(9 * time.Hour), FullTo: at.Add(12 * time.Hour), Curve: curve}
}

// 一句话里：用了多少、上限、多快、大约几点到。三种语言都说全；换时区的按那边的钟点写，跨天的后一头带日期
func TestMemoryFilling_Words(t *testing.T) {
	m := filling()
	for _, lang := range wording.Languages() {
		text := m.WordsIn(wording.Of(lang))
		for _, want := range []string{"checkout", "1.27Gi", "1.5Gi", "5.5Mi", "01-05 18:00", "21:00 UTC"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s 里应有「%s」：%s", lang.Name(), want, text)
			}
		}
	}
	if text := m.In(time.FixedZone("JST", 9*3600)).Words(); !strings.Contains(text, "01-06 03:00 到 06:00 JST 之间") {
		t.Errorf("换时区：%s", text)
	}
	m.Pods, m.FullTo = 3, m.FullTo.Add(6*time.Hour)
	if text := m.Words(); !strings.Contains(text, "01-05 18:00 到 01-06 03:00 UTC 之间") || !strings.Contains(text, "一共 3 个 Pod") {
		t.Errorf("跨天、几个 Pod：%s", text)
	}
}

// 怎么结束的各说各的
func TestMemoryEnd_Words(t *testing.T) {
	for reason, want := range map[string]string{MemoryStoppedRising: "不再涨了", MemorySlower: "涨得慢多了", MemoryRestarted: "内存从头算起", MemoryLimitRaised: "从 512Mi 调到了 1Gi"} {
		e := MemoryEnd{Reason: reason, Container: "checkout", OldLimitBytes: 512 * mib, LimitBytes: 1024 * mib}
		if text := e.WordsIn(wording.Of(wording.Chinese)); !strings.Contains(text, want) {
			t.Errorf("%s：%s", reason, text)
		}
	}
}

// 落库再读回来一样；交给模型的曲线一小时一个数，几个数照旧
func TestMemoryFilling_StoredAndForModel(t *testing.T) {
	m := filling()
	back := ParseMemoryFilling(m.JSON())
	if back == nil || back.JSON() != m.JSON() {
		t.Fatalf("读回来不一样：%+v", back)
	}
	if ParseMemoryFilling("") != nil || ParseMemoryFilling("{}") != nil {
		t.Error("空的、别的信号的为 nil")
	}
	got := IncidentEvidence{Signal: SignalMemoryFilling, Detail: m.Words(), Memory: &m}.ForModel()
	if c := got.Memory.Curve; len(c.Bytes) != 9 || c.StepSeconds != 3600 || c.Bytes[0] != 105*mib || c.Bytes[8] != 149*mib || got.Memory.NowBytes != m.NowBytes || !strings.Contains(got.Detail, "1.27Gi") {
		t.Errorf("交给模型的：%+v", got.Memory)
	}
	if len(m.Curve.Bytes) != 50 {
		t.Error("原来的不该变")
	}
}
