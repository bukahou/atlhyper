package settings

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/notify/alert"
	"AtlHyper/atlhyper_master/notify/channel/email"
	"AtlHyper/atlhyper_master/notify/channel/slack"
	"AtlHyper/atlhyper_master/notify/routing"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// outlineCase 一种配置；接收人按先后编号 1、2、3……
type outlineCase struct {
	policy    func(*database.NotifyPolicy)
	receivers []database.NotifyReceiver
	rules     []database.NotifyRule
	clusters  []string
	smtp      bool
	failed    []int64
	sent      []*database.NotifyDelivery
}

const placeholderHook = "https://hooks.example.com/services/T000/B000/placeholder-not-real"

func slackTo(name string) database.NotifyReceiver {
	return database.NotifyReceiver{Name: name, Type: "slack", Enabled: true, Config: slack.Config{WebhookURL: placeholderHook}.Stored()}
}

func outlineOf(t *testing.T, c outlineCase) *model.NotifyOutline {
	t.Helper()
	ctx := context.Background()
	q, db := newNotifyQueryService(t)
	q.notify.SMTP, q.notify.Windows, q.notify.Clusters = db.NotifySMTP, db.MaintenanceWindows, db.Cluster
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := range c.receivers {
		must(db.NotifyReceiver.Create(ctx, &c.receivers[i]))
	}
	for i := range c.rules {
		must(db.NotifyRule.Create(ctx, &c.rules[i]))
	}
	for _, id := range c.clusters {
		must(db.Cluster.Create(ctx, &database.Cluster{ClusterID: id, Name: id}))
	}
	if c.policy != nil {
		p, err := db.NotifyPolicy.Get(ctx)
		must(err)
		c.policy(p)
		must(db.NotifyPolicy.Save(ctx, p))
	}
	if c.smtp {
		must(db.NotifySMTP.Save(ctx, &database.NotifySMTP{Host: "smtp.example.com", Port: 587, User: "ops@example.com", Password: "placeholder-not-real"}))
	}
	for _, id := range c.failed {
		must(db.NotifyDelivery.Create(ctx, &database.NotifyDelivery{BatchID: fmt.Sprint("b", id), Fingerprint: "f", ReceiverID: id, ReceiverName: "x", Kind: "firing", Status: database.NotifyDeliveryAbandoned, CreatedAt: notifyQueryNow, UpdatedAt: notifyQueryNow}))
	}
	for _, d := range c.sent {
		must(db.NotifyDelivery.Create(ctx, d))
	}
	o, err := q.GetNotifyOutline(ctx)
	must(err)
	return o
}

// fixtureNotifyOutline 网页上没权限时的演示数据，也是浏览器测试用的：接收人与规则和 src/mock/notify/routing.ts 里的一样
func fixtureNotifyOutline(t *testing.T) *model.NotifyOutline {
	off := database.NotifyReceiver{Name: "Dev channel", Type: "slack", Config: slack.Config{}.Stored()}
	mail := database.NotifyReceiver{Name: "Ops mail", Type: "email", Enabled: true, Config: email.Config{ToAddresses: []string{"oncall@example.com", "sre@example.com"}}.Stored()}
	sent := func(id int64, name, status string, at time.Time) *database.NotifyDelivery {
		return &database.NotifyDelivery{BatchID: name, Fingerprint: "f", ReceiverID: id, ReceiverName: name, Kind: "firing", Status: status, CreatedAt: at, UpdatedAt: at}
	}
	last := time.Date(2026, 11, 30, 8, 31, 0, 0, time.UTC)
	return outlineOf(t, outlineCase{
		receivers: []database.NotifyReceiver{slackTo("On-call channel"), mail, off},
		clusters:  []string{"prod", "staging"}, smtp: true,
		rules: []database.NotifyRule{
			{Name: "Production, high and above", Position: 1, Enabled: true, ClusterIDs: []string{"prod"}, Sources: []string{"incident"}, MinSeverity: "high", ReceiverIDs: []int64{1, 2}},
			{Name: "Station offline", Position: 2, Enabled: true, Sources: []string{"heartbeat"}, MinSeverity: "low", ReceiverIDs: []int64{1}},
			{Name: "Staging to dev channel", Position: 3, ClusterIDs: []string{"staging"}, MinSeverity: "medium", ReceiverIDs: []int64{3}},
		},
		sent: []*database.NotifyDelivery{sent(1, "On-call channel", database.NotifyDeliverySuccess, last), sent(2, "Ops mail", database.NotifyDeliveryAbandoned, last.Add(-11*time.Minute))},
	})
}

// lines 一类事的几条去处，写成一行一条好比
func lines(o *model.NotifyOutline, source string) []string {
	out := []string{}
	for _, topic := range o.Topics {
		if topic.Source != source {
			continue
		}
		if !topic.On {
			return []string{"关着"}
		}
		for _, p := range topic.Paths {
			where := strings.Join(p.ClusterIDs, "+")
			if p.OtherClusters {
				where += "+其余"
			}
			if where == "" {
				where = "全部"
			}
			var why []string
			for _, r := range p.Rules {
				why = append(why, r.Name)
			}
			if p.ByPolicy {
				why = append(why, "策略")
			}
			rule := strings.Join(why, "+")
			var to []string
			for _, r := range p.Receivers {
				to = append(to, r.Name+map[bool]string{true: "", false: "✗"}[r.Gets]+strings.TrimSuffix("("+r.Problem+")", "()"))
			}
			out = append(out, fmt.Sprintf("%s %s %s %s [%s]", strings.Join(p.Severities, ","), where, rule, p.Outcome, strings.Join(to, " ")))
		}
	}
	return out
}

func TestNotifyOutline(t *testing.T) {
	onCall, mail := slackTo("值班"), database.NotifyReceiver{Name: "邮件", Type: "email", Enabled: true, Config: email.Config{ToAddresses: []string{"alice@example.com"}}.Stored()}
	off := slackTo("停用的")
	off.Enabled = false
	noHook := database.NotifyReceiver{Name: "没填", Type: "slack", Enabled: true, Config: slack.Config{}.Stored()}
	rule := func(name, min string, clusters, sources []string, to ...int64) database.NotifyRule {
		return database.NotifyRule{Name: name, Enabled: true, MinSeverity: min, ClusterIDs: clusters, Sources: sources, ReceiverIDs: to}
	}
	all := "critical,high,medium,low"
	cases := []struct {
		name     string
		c        outlineCase
		state    string
		incident []string
		reaches  string
	}{
		{"什么都没配", outlineCase{}, "none", []string{all + " 全部 策略 nobody []"}, ""},
		{"只有接收人：全部发给启用着的", outlineCase{receivers: []database.NotifyReceiver{onCall, off}}, "ok", []string{all + " 全部 策略 sends [值班]"}, "值班"},
		{"事件的通知关着", outlineCase{receivers: []database.NotifyReceiver{onCall}, policy: func(p *database.NotifyPolicy) { p.IncidentAlertsEnabled = false }}, "off", []string{"关着"}, ""},
		{"不到门槛的不发", outlineCase{receivers: []database.NotifyReceiver{onCall}, policy: func(p *database.NotifyPolicy) { p.MinSeverity = "high" }}, "ok",
			[]string{"critical,high 全部 策略 sends [值班]", "medium,low 全部 策略 below_min []"}, "值班"},
		{"只有一个集群时，规则点了它的名也是全部集群", outlineCase{receivers: []database.NotifyReceiver{onCall}, clusters: []string{"prod"}, rules: []database.NotifyRule{rule("生产", "high", []string{"prod"}, nil, 1)}}, "ok",
			[]string{all + " 全部 生产+策略 sends [值班]"}, "值班"},
		{"几个集群去处不同：点名的一条、其余的一条；没登记的不写", outlineCase{receivers: []database.NotifyReceiver{onCall, slackTo("开发")}, clusters: []string{"prod", "dev", "lab"},
			rules: []database.NotifyRule{rule("生产", "high", []string{"prod", "gone"}, nil, 1), rule("都不发", "low", nil, nil)}}, "ok",
			[]string{"critical,high prod 生产 sends [值班]", all + " +其余 都不发 muted []", "medium,low prod 都不发 muted []"}, "值班"},
		{"两个集群各有一条规则、发给同一个人：合成一条，两条规则都写上", outlineCase{receivers: []database.NotifyReceiver{onCall}, clusters: []string{"prod", "dev"},
			rules: []database.NotifyRule{rule("甲", "low", []string{"dev"}, nil, 1), rule("乙", "low", []string{"prod"}, nil, 1)}}, "ok", []string{all + " 全部 甲+乙 sends [值班]"}, "值班"},
		{"停用着的规则不算，也不因为它点了名就分开写", outlineCase{receivers: []database.NotifyReceiver{onCall}, clusters: []string{"prod", "dev"},
			rules: []database.NotifyRule{{Name: "停用的规则", MinSeverity: "low", ClusterIDs: []string{"prod"}, ReceiverIDs: []int64{1}}}}, "ok", []string{all + " 全部 策略 sends [值班]"}, "值班"},
		{"接收人停用了：收不到；还有别人收得到就不算有问题", outlineCase{receivers: []database.NotifyReceiver{onCall, off}, rules: []database.NotifyRule{rule("都发", "low", nil, nil, 2, 1)}}, "ok",
			[]string{all + " 全部 都发 sends [值班 停用的✗(disabled)]"}, "值班"},
		{"只指着停用的：谁也收不到", outlineCase{receivers: []database.NotifyReceiver{onCall, off}, rules: []database.NotifyRule{rule("都发", "low", nil, nil, 2)}}, "none",
			[]string{all + " 全部 都发 cannot [停用的✗(disabled)]"}, ""},
		{"没填 Webhook、发件设置没配：写明缺什么", outlineCase{receivers: []database.NotifyReceiver{onCall, noHook, mail}}, "partly",
			[]string{all + " 全部 策略 sends [值班 没填✗(no_webhook) 邮件✗(no_smtp)]"}, "值班"},
		{"发件设置配好了，邮件收得到", outlineCase{receivers: []database.NotifyReceiver{mail}, smtp: true}, "ok", []string{all + " 全部 策略 sends [邮件]"}, "邮件"},
		{"上一次没发成：照样会发，但要说", outlineCase{receivers: []database.NotifyReceiver{onCall}, failed: []int64{1}}, "partly", []string{all + " 全部 策略 sends [值班(last_failed)]"}, "值班"},
		{"规则指的接收人都删了", outlineCase{receivers: []database.NotifyReceiver{onCall}, rules: []database.NotifyRule{rule("旧的", "high", nil, []string{"incident"}, 99)}}, "partly",
			[]string{"critical,high 全部 旧的 nobody []", "medium,low 全部 策略 sends [值班]"}, "值班"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := outlineOf(t, c.c)
			if got := lines(o, "incident"); !slices.Equal(got, c.incident) {
				t.Errorf("事件的去处：\n%s\n应为：\n%s", strings.Join(got, "\n"), strings.Join(c.incident, "\n"))
			}
			var reaches []string
			for _, r := range o.Reaches {
				reaches = append(reaches, r.Name)
			}
			if o.State != c.state || strings.Join(reaches, " ") != c.reaches {
				t.Errorf("结论 %s、送到 %v，应为 %s、%s", o.State, reaches, c.state, c.reaches)
			}
		})
	}
}

// 每一类事都有一行，先后固定；K8s 事件默认关着，Station 失联只有「严重」这一档
func TestNotifyOutline_EveryLiveSource(t *testing.T) {
	o := outlineOf(t, outlineCase{receivers: []database.NotifyReceiver{slackTo("值班")}})
	got := []string{}
	for _, topic := range o.Topics {
		got = append(got, topic.Source+": "+strings.Join(lines(o, topic.Source), "；"))
	}
	want := []string{"incident: critical,high,medium,low 全部 策略 sends [值班]", "heartbeat: critical 全部 策略 sends [值班]", "telemetry: high,medium 全部 策略 sends [值班]"}
	if !slices.Equal(got, want) {
		t.Errorf("各类事：\n%s\n应为：\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if o.LastDelivery != nil {
		t.Errorf("从没发过时不该有最近一次：%+v", o.LastDelivery)
	}
}

// 每一档都与分发时问到的一样：拿同一份配置逐档去问 routing.Route
func TestNotifyOutline_AgreesWithRouting(t *testing.T) {
	receivers := []database.NotifyReceiver{slackTo("甲"), slackTo("乙")}
	rules := []database.NotifyRule{
		{Name: "一", Enabled: true, MinSeverity: "critical", ClusterIDs: []string{"prod"}, ReceiverIDs: []int64{1}},
		{Name: "二", Enabled: true, MinSeverity: "medium", Sources: []string{"incident", "telemetry"}, ReceiverIDs: []int64{2}},
	}
	o := outlineOf(t, outlineCase{receivers: receivers, rules: rules, clusters: []string{"prod", "dev"}, policy: func(p *database.NotifyPolicy) { p.MinSeverity = "medium" }})
	policy := &database.NotifyPolicy{MinSeverity: "medium"}
	var rs []*database.NotifyReceiver
	for i := range receivers {
		rs = append(rs, &receivers[i])
	}
	for _, live := range routing.LiveSources() {
		for _, cluster := range []string{"prod", "dev"} {
			for _, severity := range live.Severities {
				d := routing.Route(policy, []*database.NotifyRule{&rules[0], &rules[1]}, rs, routing.Target{ClusterID: cluster, Source: live.Source, Severity: severity})
				var want []string
				for _, r := range d.Deliverable() {
					want = append(want, r.Name)
				}
				if got := receiversFor(o, live.Source, cluster, severity); !slices.Equal(got, want) {
					t.Errorf("%s %s %s 发给 %v，分发时是 %v", live.Source, cluster, severity, got, want)
				}
			}
		}
	}
}

func receiversFor(o *model.NotifyOutline, source alert.Source, cluster string, severity alert.Severity) []string {
	var got []string
	for _, topic := range o.Topics {
		for _, p := range topic.Paths {
			everywhere := len(p.ClusterIDs) == 0 && !p.OtherClusters
			here := everywhere || slices.Contains(p.ClusterIDs, cluster) || (p.OtherClusters && cluster == "dev")
			if topic.Source == string(source) && here && slices.Contains(p.Severities, string(severity)) {
				for _, r := range p.Receivers {
					got = append(got, r.Name)
				}
			}
		}
	}
	return got
}

// 正在压着通知的几条、最近一次发出去的
func TestNotifyOutline_QuietAndLast(t *testing.T) {
	ctx := context.Background()
	q, db := newNotifyQueryService(t)
	q.notify.SMTP, q.notify.Windows, q.notify.Clusters = db.NotifySMTP, db.MaintenanceWindows, db.Cluster
	id := seedReceiver(t, db, "值班", true)
	for _, d := range []time.Duration{-2 * time.Hour, -time.Hour, time.Hour} { // 两条生效着、一条还没开始
		if err := db.NotifySilence.Create(ctx, &database.NotifySilence{StartsAt: notifyQueryNow.Add(d), EndsAt: notifyQueryNow.Add(3 * time.Hour), CreatedBy: "admin"}); err != nil {
			t.Fatal(err)
		}
	}
	for i, status := range []string{database.NotifyDeliveryFailed, database.NotifyDeliverySuccess} {
		at := notifyQueryNow.Add(time.Duration(i-5) * time.Minute)
		if err := db.NotifyDelivery.Create(ctx, &database.NotifyDelivery{BatchID: status, Fingerprint: "f", ReceiverID: id, ReceiverName: "值班", Kind: "firing", Status: status, CreatedAt: at, UpdatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	later, at := seedReceiver(t, db, "邮件", true), notifyQueryNow.Add(-time.Minute)
	if err := db.NotifyDelivery.Create(ctx, &database.NotifyDelivery{BatchID: "later", Fingerprint: "f", ReceiverID: later, ReceiverName: "邮件", Kind: "firing", Status: database.NotifyDeliverySuccess, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	o, err := q.GetNotifyOutline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if o.ActiveSilences != 2 || o.ActiveWindows != 0 || o.State != model.NotifyOutlineOK {
		t.Errorf("静默 %d、时段 %d、结论 %s", o.ActiveSilences, o.ActiveWindows, o.State)
	}
	if o.LastDelivery == nil || *o.LastDelivery != (model.NotifyOutlineDelivery{At: "2026-11-15T09:59:00Z", ReceiverName: "邮件", Status: "success"}) {
		t.Errorf("最近一次 %+v", o.LastDelivery)
	}
}

func TestWebFixtures_NotifyOutline(t *testing.T) {
	querytest.CheckWebFixtures(t, map[string]any{"../../../src/mock/notify/outline": fixtureNotifyOutline(t)})
}
