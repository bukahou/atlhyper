package template

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/alert"
	"AtlHyper/atlhyper_master/notify/channel/email"
	"AtlHyper/atlhyper_master/notify/channel/slack"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
)

// zh 中文的文案
var zh = wording.Of(wording.Chinese)

// 每种说明都有自己的句子与中文说法（新加一种而忘了写，这里会失败）
func TestNoticeTextCoversEveryKind(t *testing.T) {
	for _, kind := range aiops.ActivityKinds {
		n := &alert.Notice{Kind: kind, Details: map[string]string{alert.NoticeDetailActor: "Alice", alert.NoticeDetailTo: "Bob", alert.NoticeDetailPlanTitle: "调大内存"}}
		if sentence := NoticeSentence(zh, n); sentence == string(kind) || sentence == "" {
			t.Errorf("%s 没有句子", kind)
		}
		if text := NoticeKindText(zh, kind); text == string(kind) {
			t.Errorf("%s 没有中文说法", kind)
		}
	}
}

// 方案失败分两种：下发就失败，与观察期满没达标又改不回去
func TestNoticeSentencePlanFailed(t *testing.T) {
	n := &alert.Notice{Kind: aiops.ActivityPlanFailed, Details: map[string]string{alert.NoticeDetailPlanTitle: "重启", alert.NoticeDetailPlanCode: model.PlanCodeCommandFailed}}
	if got := NoticeSentence(zh, n); got != "方案「重启」下发失败" {
		t.Errorf("下发失败: %s", got)
	}
	n.Details[alert.NoticeDetailPlanCode] = model.PlanCodeCriteriaNotMet
	if got := NoticeSentence(zh, n); !strings.Contains(got, "没达标") || !strings.Contains(got, "改不回去") {
		t.Errorf("没达标: %s", got)
	}
	n.Details[alert.NoticeDetailPlanCode] = model.PlanCodeTooFewRequests
	if got := NoticeSentence(zh, n); !strings.Contains(got, "请求太少") || strings.Contains(got, "没达标") {
		t.Errorf("数据不够不是没达标: %s", got)
	}
}

// 发往 Slack 时人名与留言里的控制字符被转义；配了对外地址时带事件链接
func TestRenderNoticeSlack(t *testing.T) {
	r, err := NewAlertRenderer("https://atlhyper.example.com", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := &alert.Notice{Kind: aiops.ActivityHandedOff, IncidentID: "inc-1", ClusterID: "prod", Subject: "shop/deployment/api",
		Details:   map[string]string{alert.NoticeDetailActor: "<!channel>", alert.NoticeDetailTo: "Bob", alert.NoticeDetailNote: "a <b> & c"},
		CreatedAt: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)}
	msg, err := r.RenderNotice(slack.Type, n, n.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg.Subject+msg.Body, "<!channel>") || !strings.Contains(msg.Body, "a &lt;b&gt; &amp; c") {
		t.Errorf("没转义: %s / %s", msg.Subject, msg.Body)
	}
	if !strings.Contains(msg.Subject, "[prod] Deployment shop/api · &lt;!channel&gt; 把这起事件转交给 Bob") ||
		!strings.Contains(msg.Body, "https://atlhyper.example.com/incidents/inc-1") || !strings.Contains(msg.Body, "转交") {
		t.Errorf("消息: %s\n%s", msg.Subject, msg.Body)
	}
}

// 说明类消息正文里的主体与方案改的对象写成「类型 命名空间/名字」，不出实体键
func TestRenderNotice_BodyEntitiesDescribed(t *testing.T) {
	r, err := NewAlertRenderer("", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := &alert.Notice{Kind: aiops.ActivityPlanRolledBack, IncidentID: "inc-1", ClusterID: "prod", Subject: "shop/deployment/api",
		Details:   map[string]string{alert.NoticeDetailPlanTitle: "调大内存", alert.NoticeDetailPlanTarget: "shop/statefulset/db"},
		CreatedAt: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)}
	msg, err := r.RenderNotice(email.Type, n, n.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"主体: Deployment shop/api", "对象: StatefulSet shop/db"} {
		if !strings.Contains(msg.Body, want) {
			t.Errorf("缺少 %q：\n%s", want, msg.Body)
		}
	}
	for _, key := range []string{"shop/deployment/api", "shop/statefulset/db"} {
		if strings.Contains(msg.Body, key) {
			t.Errorf("正文里还有实体键 %q：\n%s", key, msg.Body)
		}
	}
}

// 同一起事件几份方案的结果：标题那句带上改动类型，分得开
func TestNoticeSentenceNamesPlanChange(t *testing.T) {
	n := &alert.Notice{Kind: aiops.ActivityPlanSucceeded, Details: map[string]string{alert.NoticeDetailPlanTitle: "调大内存", alert.NoticeDetailPlanChange: model.ChangeSetResources}}
	if got := NoticeSentence(zh, n); got != "方案「调大内存」（改 CPU / 内存）观察期满，指标达标" {
		t.Errorf("达标: %s", got)
	}
	n.Details[alert.NoticeDetailPlanChange] = model.ChangeScale
	if got := NoticeSentence(zh, n); got != "方案「调大内存」（调副本数）观察期满，指标达标" {
		t.Errorf("调副本数: %s", got)
	}
	// 指标达标与指令执行没有分开说：没有回执的不写成执行完成
	n.Details[alert.NoticeDetailPlanExecution] = model.PlanExecCurrentValue
	if got := NoticeSentence(zh, n); !strings.Contains(got, "指标达标；指令：没有执行回执") {
		t.Errorf("没有回执: %s", got)
	}
	n.Kind, n.Details[alert.NoticeDetailPlanExecution] = aiops.ActivityPlanRolledBack, model.PlanExecConfirmed
	if got := NoticeSentence(zh, n); !strings.Contains(got, "已改回原值；改回去的指令：Station 回报执行成功") {
		t.Errorf("已改回: %s", got)
	}
}

// 规则建的方案没有标题：通知里写改动的叫法，哪种语言都用那种语言的
func TestNoticeSentence_PlanWithoutTitle(t *testing.T) {
	n := &alert.Notice{Kind: aiops.ActivityPlanAuto, Details: map[string]string{alert.NoticeDetailPlanChange: model.ChangeCaptureProfile}}
	for lang, want := range map[wording.Language]string{
		wording.Chinese: "AtlHyper 按白名单自己执行了方案「抓协程剖析」（抓协程剖析）（只读，不改任何东西）",
		wording.English: "AtlHyper ran plan “Capture profile” (Capture profile) on its own, as the allowlist permits (read-only, nothing is changed)",
	} {
		if got := NoticeSentence(wording.Of(lang), n); got != want {
			t.Errorf("%s：%s", lang, got)
		}
	}
}

// 换镜像时镜像仓库也变了：三种语言的说明里都写出原来的与换成的；没变的不写
func TestNoticeSentence_RepositoryChanged(t *testing.T) {
	notice := func(details map[string]string) *alert.Notice {
		return &alert.Notice{Kind: aiops.ActivityPlanSucceeded, Details: details}
	}
	details := map[string]string{alert.NoticeDetailPlanTitle: "换镜像", alert.NoticeDetailPlanChange: model.ChangeUpdateImage,
		alert.NoticeDetailRepositoryFrom: "docker.io/library/postgres", alert.NoticeDetailRepositoryTo: "ghcr.io/example/postgres"}
	for _, lang := range wording.Languages() {
		c := wording.Of(lang)
		if got := NoticeSentence(c, notice(details)); !strings.Contains(got, "docker.io/library/postgres → ghcr.io/example/postgres") {
			t.Errorf("%s 没写出仓库的变化：%s", lang, got)
		}
		if got := NoticeSentence(c, notice(map[string]string{alert.NoticeDetailPlanTitle: "换镜像"})); strings.Contains(got, "→") {
			t.Errorf("%s 仓库没变也写了：%s", lang, got)
		}
	}
}
