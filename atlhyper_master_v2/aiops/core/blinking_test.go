package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 断一阵好一阵的：断够三次、加起来三分钟之后，中间好的那一小段接着用断着时的风险；次数或时间不够、好了三分钟、这一轮证据不全的不接
func TestBlinkingWorkloads_Hold(t *testing.T) {
	const key = "shop/deployment/cart"
	type part struct{ down, up time.Duration }
	times := func(n int, p part) (out []part) {
		for range n {
			out = append(out, p)
		}
		return out
	}
	for _, c := range []struct {
		name  string
		parts []part // 最后一段的 up 走完时看
		gap   bool   // 最后一轮有一路没采到
		want  float64
	}{
		{"断一分钟好半分钟，三次", times(3, part{time.Minute, 30 * time.Second}), false, 0.6},
		{"只断过两次，每次两分钟", times(2, part{2 * time.Minute, 30 * time.Second}), false, 0},
		{"断了四次，每次二十秒", times(4, part{20 * time.Second, time.Minute}), false, 0},
		{"断过三次，隔得很远", times(3, part{2 * time.Minute, 6 * time.Minute}), false, 0},
		{"第三次之后好了三分多钟", append(times(2, part{time.Minute, 30 * time.Second}), part{time.Minute, 200 * time.Second}), false, 0},
		{"这一轮证据不全", times(3, part{time.Minute, 30 * time.Second}), true, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var b blinkingWorkloads
			now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
			got := 0.0
			round := func(available int, risk float64, gap bool) {
				sr := &aiops.SubjectRisk{SubjectKey: key, RFinal: risk, Serving: &aiops.WorkloadReplicas{Desired: 1, Available: available}}
				if gap {
					sr.Evidence = &aiops.SubjectEvidence{Gaps: []aiops.EvidenceGap{{}}}
				}
				risks := map[string]*aiops.SubjectRisk{key: sr}
				b.hold("c1", risks, now)
				got = risks[key].RFinal
				if risks[key].Serving.Available != available {
					t.Fatalf("副本数要用这一轮的")
				}
				now = now.Add(10 * time.Second)
			}
			for i, p := range c.parts {
				for range p.down / (10 * time.Second) {
					round(0, 0.6, false)
				}
				n := int(p.up / (10 * time.Second))
				for j := range n {
					round(1, 0, c.gap && i == len(c.parts)-1 && j == n-1)
				}
			}
			if got != c.want {
				t.Errorf("好着的那一轮风险 %.2f，应为 %.2f", got, c.want)
			}
		})
	}
}

// 断够了次数的，从第一次断算起、不用再等保持期开；单凭这个不到升级的线，升级照旧再看
func TestBlinkingWorkloads_CountsFromFirstOutage(t *testing.T) {
	const key = "shop/deployment/cart"
	var b blinkingWorkloads
	broke := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	var last *aiops.SubjectRisk
	for now := broke; now.Before(broke.Add(5 * time.Minute)); now = now.Add(10 * time.Second) {
		down := now.Sub(broke)%(90*time.Second) < time.Minute // 断一分钟好半分钟
		last = &aiops.SubjectRisk{SubjectKey: key, Serving: &aiops.WorkloadReplicas{Desired: 1, Available: 1}}
		if down {
			last.RFinal, last.Serving.Available = 0.7, 0
		}
		risks := map[string]*aiops.SubjectRisk{key: last}
		b.hold("c1", risks, now)
		if last = risks[key]; now.Sub(broke) < 3*time.Minute && last.Confirmed != nil {
			t.Fatalf("断了 %v 还不够次数", now.Sub(broke))
		}
	}
	if last.Confirmed == nil || !last.Confirmed.Since.Equal(broke) || last.Confirmed.RFinal > sustainedOpensAt {
		t.Errorf("得 %+v，要从 %v 起、不过 %v", last.Confirmed, broke, sustainedOpensAt)
	}
}
