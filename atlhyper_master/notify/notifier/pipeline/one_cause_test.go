package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
)

var tunnelRule = cogroup.OneCauseRule(model.CoGroupKindEntry, &aiops.SharedObject{Kind: "deployment", Namespace: "edge", Name: "tunnel"})

// gathered 模拟引擎把几起合成一件（一个原因弄坏一片）
func (h *harness) gathered(group, rule string, members ...string) {
	h.t.Helper()
	for _, id := range members {
		h.p.process(submission{coMember: &coMemberUpdate{member: alert.IncidentFingerprint(id), group: alert.CoGroupFingerprint(group),
			representative: group, subject: subjectOf(id), rule: rule}})
	}
}

// subjectOf 隧道组件在命名空间 edge 里，别的都在 shop
func subjectOf(id string) string {
	if id == "tunnel" {
		return "edge/deployment/tunnel"
	}
	return "shop/deployment/" + id
}

func deploymentAlert(id string, severity alert.Severity) alert.Alert {
	a := incidentAlert(id, "prod", severity)
	a.Labels = map[string]string{alert.LabelNamespace: "shop", alert.LabelSubject: subjectOf(id), alert.LabelSubjectType: "deployment"}
	return a
}

func (h *harness) settleGroup() {
	h.advance(time.Second)
	h.advance(groupWait)
}

var together = cogroup.OneCauseRule(model.CoGroupKindTogether, nil)

// 几处一起坏：一条；后来牵连进来的：第一次有还没写到过名字的补一条，之后不再补；全都好了一条
func TestOneCause_OneMessageAndOneMore(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	first := []string{"a", "b", "c"}
	h.gathered("a", together, first...)
	for _, id := range first {
		h.submit(deploymentAlert(id, alert.SeverityHigh))
	}
	h.settleGroup()
	if m := h.wantSent(1)[0]; !strings.Contains(m.subject, "3 个应用同一分钟一起坏了 · a、b、c；多半是同一个原因，源头还不知道") {
		t.Errorf("第一条：%+v", m)
	}
	if d := h.deliveries(alert.CoGroupFingerprint("a")); len(d) != 1 || d[0].TitleCode != alert.TitleCoGroupTogether || d[0].TitleParams["count"] != "3" {
		t.Errorf("送达记录：%+v", d)
	}
	join := func(ids ...string) {
		h.gathered("a", together, ids...)
		for _, id := range ids {
			h.submit(deploymentAlert(id, alert.SeverityHigh))
		}
		for range 7 {
			h.advance(time.Minute)
		}
	}
	join("d")
	if m := h.wantSent(2)[1]; !strings.Contains(m.subject, "4 个应用同一分钟一起坏了 · 又多了 d；先前说过的 a、b、c") {
		t.Errorf("后来牵连进来的补一条，写到它的名字：%+v", m)
	}
	join("e", "f", "g")
	join("h", "i", "j", "k", "l", "m", "n", "o", "p")
	h.wantSent(2)
	for _, id := range strings.Split("a b c d e f g h i j k l m n o p", " ") {
		h.submit(resolved(deploymentAlert(id, alert.SeverityHigh)))
	}
	h.settleGroup()
	h.advance(6 * time.Minute)
	if m := h.wantSent(3)[2]; !strings.Contains(m.subject, "好了 · 一起坏的 16 个应用都好了：a、b、c、d、e 等 16 个") {
		t.Errorf("全都好了：%+v", m)
	}
}

// 一组只有一条规则，以最后到的为准：先归进来、后来没有再算进去的那个还带着旧的共同点，不再拿它写
func TestOneCause_LastRuleWins(t *testing.T) {
	inShop := cogroup.OneCauseRule(model.CoGroupKindTogether, &aiops.SharedObject{Kind: aiops.SharedNamespace, Name: "shop"})
	for range 30 { // 拿到哪一条取决于遍历的先后：多放几遍
		h := newHarness(t)
		h.addReceiver("值班频道")
		h.gathered("a", inShop, "a", "b", "entry")
		h.gathered("a", together, "a", "b", "c")
		for _, id := range []string{"a", "b", "c", "entry"} {
			h.submit(deploymentAlert(id, alert.SeverityHigh))
		}
		h.settleGroup()
		if m := h.wantSent(1)[0]; strings.Contains(m.subject, "都在命名空间") {
			t.Fatalf("还写着旧的共同点：%+v", m)
		}
	}
}

// 前几个各自说过了，整件的那一条还在等着发的时候又牵连进来一处：发出去的就写着它，不再补说「又多了」
func TestOneCause_JoinsBeforeItIsSent(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	for _, id := range []string{"a", "b"} {
		h.submit(deploymentAlert(id, alert.SeverityHigh))
	}
	h.settleGroup()
	h.gathered("a", together, "a", "b", "c")
	h.advance(time.Second)
	told := len(h.wantSent(1))
	h.submit(deploymentAlert("c", alert.SeverityHigh))
	h.advance(time.Second)
	h.gathered("a", together, "d")
	h.submit(deploymentAlert("d", alert.SeverityHigh))
	for range 14 {
		h.advance(time.Minute)
	}
	if m := h.wantSent(told + 1)[told]; !strings.Contains(m.subject, "4 个应用同一分钟一起坏了 · a、b、c、d；") {
		t.Errorf("整件的那一条：%s", m.subject)
	}
}

// 牵连进来的比说过的重：补一条；已经在里面的后来自己变重：它自己说
func TestOneCause_Heavier(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.gathered("a", together, "a", "b", "c")
	for _, id := range []string{"a", "b", "c"} {
		h.submit(deploymentAlert(id, alert.SeverityMedium))
	}
	h.settleGroup()
	h.wantSent(1)
	h.advance(time.Minute)
	h.gathered("a", together, "d")
	h.submit(deploymentAlert("d", alert.SeverityHigh))
	for range 6 {
		h.advance(time.Minute)
	}
	if m := h.wantSent(2)[1]; !strings.Contains(m.subject, "4 个应用同一分钟一起坏了 · 又多了 d") {
		t.Errorf("更重的牵连进来：%+v", m)
	}
	h.submit(deploymentAlert("b", alert.SeverityCritical))
	for range 6 {
		h.advance(time.Minute)
	}
	if m := h.wantSent(3)[2]; !strings.Contains(m.subject, "shop/b") {
		t.Errorf("里面的 b 又坏得更重，该它自己说：%+v", m)
	}
}

// 入口先自成一组、说过了；看出是组件断了时不马上再说一遍，等组件自己坏到该告诉人，补一条写明是它
func TestOneCause_EntriesToldFirst(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	entries := []string{"a", "b", "c"}
	for _, id := range entries {
		h.coMember(id, "a")
		h.submit(probeAlert(id, alert.SeverityCritical))
	}
	h.settleGroup()
	h.wantSent(1)
	h.gathered("tunnel", tunnelRule, "tunnel", "a", "b", "c")
	for range 6 {
		h.advance(time.Minute)
	}
	h.wantSent(1)
	h.submit(deploymentAlert("tunnel", alert.SeverityHigh))
	for range 6 {
		h.advance(time.Minute)
	}
	m := h.wantSent(2)[1]
	if !strings.Contains(m.subject, "Deployment edge/tunnel 断了，3 个网址从外面打不开 · a.example.com、b.example.com、c.example.com") {
		t.Errorf("补的那一条：%+v", m)
	}
	stored := alertFromRow(h.storedAlert(alert.CoGroupFingerprint("tunnel")))
	if got := stored.TitleText(wording.Of(wording.English)); !strings.Contains(got, "Deployment edge/tunnel went down, 3 sites can’t be opened from outside") {
		t.Errorf("英文的标题：%s", got)
	}
	h.restart() // 重启后不再说一遍；好了只说一条
	h.gathered("tunnel", tunnelRule, "tunnel", "a", "b", "c")
	for range 6 {
		h.advance(time.Minute)
	}
	h.wantSent(2)
	for _, id := range entries {
		h.submit(resolved(probeAlert(id, alert.SeverityCritical)))
	}
	h.submit(resolved(deploymentAlert("tunnel", alert.SeverityHigh)))
	for range 6 {
		h.advance(time.Minute)
	}
	if m := h.wantSent(3)[2]; !strings.Contains(m.subject, "好了") {
		t.Errorf("好了的那条：%+v", m)
	}
}

// 有的好了、有的十分钟还没好：说一次还剩谁；整件好过之后只有一个又坏了：它自己说，不再当成一片
func TestOneCause_LeftBehindAndAgain(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	ids := []string{"a", "b", "c", "d"}
	h.gathered("a", together, ids...)
	for _, id := range ids {
		h.submit(deploymentAlert(id, alert.SeverityHigh))
		h.setIncidentState(id, string(aiops.StateIncident))
	}
	h.settleGroup()
	h.wantSent(1)
	good := func(ids ...string) {
		for _, id := range ids {
			h.setIncidentEnded(id, h.clock.now())
			h.submit(resolved(deploymentAlert(id, alert.SeverityHigh)))
		}
	}
	good("a", "b", "d")
	for range 9 {
		h.advance(time.Minute)
	}
	h.wantSent(1)
	for range 4 {
		h.advance(time.Minute)
	}
	if m := h.wantSent(2)[1]; !strings.Contains(m.body, "c，还没好，已经 11 分钟；一起坏的另外 3 个好了") {
		t.Errorf("还剩谁：%+v", m)
	}
	for range 20 {
		h.advance(time.Minute)
	}
	h.wantSent(2)
	good("c")
	for range 6 {
		h.advance(time.Minute)
	}
	h.wantSent(3)
	h.setIncidentState("b", string(aiops.StateIncident))
	h.submit(deploymentAlert("b", alert.SeverityHigh))
	for range 6 {
		h.advance(time.Minute)
	}
	m := h.wantSent(4)[3]
	if !strings.Contains(m.subject, "shop/b") || strings.Contains(m.subject, "一起坏") {
		t.Errorf("只有 b 又坏了，该只说 b：%+v", m)
	}
}

// 共同的那一处三种语言都写得出，每一种都有
func TestOneCause_SharedWords(t *testing.T) {
	kinds := []string{aiops.SharedDatabase, aiops.SharedExternal, aiops.SharedService, aiops.SharedNode, aiops.SharedRelease, aiops.SharedNamespace}
	for _, language := range []wording.Language{wording.Chinese, wording.Japanese, wording.English} {
		c := wording.Of(language)
		for _, kind := range kinds {
			if !strings.Contains(c.OneCause.Shared[kind], "{name}") {
				t.Errorf("%v 没有 %s 的说法", language, kind)
			}
		}
		if len(c.OneCause.Shared) != len(kinds) {
			t.Errorf("%v 多了：%v", language, c.OneCause.Shared)
		}
	}
}
