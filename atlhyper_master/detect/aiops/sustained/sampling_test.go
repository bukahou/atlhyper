package sustained

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// 四个服务的请求同一刻只剩两成：入口数到的没少才是采样改了；入口也少了、入口多失败了的，照旧一个个报；没有入口可对的照旧一个个判，另外标出分不清（通知合成一条）
func TestSampling_OnlyWhenTheEntryDisagrees(t *testing.T) {
	const all = "map[cart:[2] front:[2] orders:[2] stock:[2]]"
	for _, tc := range []struct {
		name         string
		entry, fails float64 // 出事之后入口每秒几个请求、失败百分之几
		noEntry      bool
		share        float64
		want         string
		sampled      bool
		unsure       bool
	}{
		{name: "入口照常", entry: 3, share: 0.2, want: "map[]", sampled: true},
		{name: "入口也少了", entry: 0.6, share: 0.2, want: all},
		{name: "请求在入口就失败了", entry: 3, fails: 80, share: 0.2, want: all},
		{name: "没有入口的数可对", noEntry: true, share: 0.2, want: all, sampled: true, unsure: true},
		{name: "一个请求都没有：不是采样", entry: 3, share: 0, want: "map[]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newSteadyWorld("front", "cart", "orders", "stock")
			w.around.Calls = []Call{{From: aiops.IngressEntityKey("shop/front"), To: keyOf("front")}}
			entry, fails := 3.0, 0.0
			w.also = func(otel *cluster.OTelSnapshot) {
				if !tc.noEntry {
					otel.SLOIngress = []slo.IngressSLO{{ServiceKey: "shop/front", RPS: entry, ErrorRate: fails}}
				}
			}
			w.pass(70 * time.Minute)
			entry, fails = tc.entry, tc.fails
			for _, n := range w.names {
				w.rate[n] = tc.share * w.usualRate
			}
			got := w.pass(25 * time.Minute)
			if tc.share > 0 {
				want(t, tc.name, got, tc.want)
			}
			kept, on := w.tracker.TracesKept("east")
			if on != tc.sampled || on && (kept.Share < 0.15 || kept.Share > 0.3 || kept.Unsure != tc.unsure) {
				t.Errorf("只剩几成：得 %+v %v", kept, on)
			}
		})
	}
}
