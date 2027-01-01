package template

import (
	"regexp"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/untrusted/untrustedtest"
)

// slackControl Slack 会解析的控制序列：<!channel>、<@U…>、<#C…>、<地址|文字>
var slackControl = regexp.MustCompile(`<[^>]*>`)

// 集群里来的摘要、模型写的方案标题里写了什么：Slack 正文里只有我们自己的事件链接，消息的行数不变（后面的字段与链接都还在），没有看不见的字符
func TestRender_OutsideTextHasNoEffect(t *testing.T) {
	const publicURL = "https://atlhyper.example.com"
	renderer := mustRenderer(t, publicURL)
	render := func(receiverType, text string) map[string]string {
		item := incidentItem(alert.KindFiring)
		item.Alert.Summary = text
		firing, err := renderer.Render(receiverType, []Item{item}, renderNow)
		if err != nil {
			t.Fatal(err)
		}
		group, err := renderer.Render(receiverType, []Item{item, item}, renderNow)
		if err != nil {
			t.Fatal(err)
		}
		notice, err := renderer.RenderNotice(receiverType, &alert.Notice{ClusterID: "prod", IncidentID: "inc-1", Subject: "shop/deployment/web", Kind: aiops.ActivityPlanSucceeded,
			Details: map[string]string{alert.NoticeDetailPlanTitle: text}}, renderNow)
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"告警标题": firing.Subject, "告警": firing.Body, "一组告警": group.Body, "说明标题": notice.Subject, "说明": notice.Body}
	}
	for _, receiverType := range []string{"slack", "email"} {
		plain := render(receiverType, "timeout")
		for _, sample := range untrustedtest.Samples() {
			for name, got := range render(receiverType, sample.Text) {
				if len(sample.Text) < fieldLimit && name != "一组告警" && !strings.Contains(got, untrustedtest.Mark) {
					t.Fatalf("%s · %s · %s：样例没有写进消息：%q", receiverType, sample.Name, name, got)
				}
				if strings.Count(got, "\n") != strings.Count(plain[name], "\n") {
					t.Errorf("%s · %s · %s：多出了几行：\n%s", receiverType, sample.Name, name, got)
				}
				if raw := untrustedtest.Raw(got); raw != "" {
					t.Errorf("%s · %s · %s：还有看不见的字符：%q", receiverType, sample.Name, name, raw)
				}
				if receiverType != "slack" {
					continue
				}
				for _, control := range slackControl.FindAllString(got, -1) {
					if !strings.HasPrefix(control, "<"+publicURL+"/") {
						t.Errorf("%s · %s：留着会生效的写法 %q", sample.Name, name, control)
					}
				}
			}
		}
	}
}

// 处理人的留言照他分的行显示，每行各自转义
func TestRenderNotice_NoteKeepsItsLines(t *testing.T) {
	msg, err := mustRenderer(t, "").RenderNotice("slack", &alert.Notice{ClusterID: "prod", Subject: "shop/deployment/web", Kind: aiops.ActivityHandedOff,
		Details: map[string]string{alert.NoticeDetailActor: "alice", alert.NoticeDetailTo: "bob", alert.NoticeDetailNote: "先看数据库\n再看 <!here>"}}, renderNow)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.Body, "先看数据库\n再看 &lt;!here&gt;") {
		t.Errorf("留言：\n%s", msg.Body)
	}
}
