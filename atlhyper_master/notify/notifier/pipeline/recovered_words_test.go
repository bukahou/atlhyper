package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/wording"
)

// 一片都好了、归在下面的还有没好的：不说「全都好了」。只剩错误日志、已经降下来在确认的，不算没好；还降不下来的照写
func TestGroupRecovered_NeverSaysBothWays(t *testing.T) {
	for _, c := range []struct {
		name              string
		subject           string
		clearing          bool
		wants, mustNotSay string
	}{
		{"错误日志已经降下来", "_cluster/logs/global", true, "一起坏的 3 个应用都好了：a、b、c，一共坏了 1 分钟", "还没好的"},
		{"错误日志还没降下来", "_cluster/logs/global", false, "一起坏的 3 个应用都好了：a、b、c，一共坏了 1 分钟，还没好的：全集群的错误日志", "全都好了"},
		{"别的还在确认中", "shop/service/gw", true, "一起坏的 3 个应用都好了：a、b、c，一共坏了 1 分钟，还没好的：服务 shop/gw", "全都好了"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.addReceiver("值班频道")
			h.setIncidentState("other", "incident")
			ids := []string{"a", "b", "c"}
			h.gathered("a", together, ids...)
			for _, id := range ids {
				h.submit(deploymentAlert(id, alert.SeverityHigh))
			}
			h.link("other", "a", c.subject)
			other := incidentAlert("other", "prod", alert.SeverityHigh)
			other.Labels[alert.LabelSubject] = c.subject
			h.submit(other)
			h.settleGroup()
			h.advance(groupWait)
			h.wantSent(1)
			for _, id := range ids {
				h.submit(resolved(deploymentAlert(id, alert.SeverityHigh)))
			}
			h.setIncidentClearing("other", c.clearing)
			h.settleGroup()
			h.advance(6 * time.Minute)
			if m := h.wantSent(2)[1]; !strings.Contains(m.subject+m.body, c.wants) || strings.Contains(m.subject, c.mustNotSay) {
				t.Errorf("该写 %q、不写 %q，得 %q\n%s", c.wants, c.mustNotSay, m.subject, m.body)
			}
		})
	}
}

// 三种语言都不会一边说全好了一边列还没好的
func TestGroupRecovered_Languages(t *testing.T) {
	for lang, all := range map[wording.Language]string{wording.Chinese: "全都好了", wording.Japanese: "すべて直りました", wording.English: "All of them recovered"} {
		f := alert.SummaryFacts{Code: alert.SummaryGroupRecovered, LastedSeconds: 1800}
		if text := f.Text(wording.Of(lang)); !strings.Contains(text, all) {
			t.Errorf("%s：都好了的照旧：%s", lang, text)
		}
		f.Left = []string{"shop/service/gw"}
		if text := f.Text(wording.Of(lang)); strings.Contains(text, all) || !strings.Contains(text, "shop/gw") {
			t.Errorf("%s：%s", lang, text)
		}
	}
}
