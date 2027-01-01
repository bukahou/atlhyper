package admin

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/operations"
	settingsquery "AtlHyper/atlhyper_master/api/query/settings"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/notify/alert"
	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/notify/channel/channeltest"
	"AtlHyper/atlhyper_master/notify/pipeline"
	"AtlHyper/atlhyper_master/notify/template"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/goldenfile"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/common/crypto"
)

var updateNotifyChannels = flag.Bool("update-notify-channels", false, "按现在的代码重写 testdata/notify_channels.golden")

const channelsTestKey = "placeholder-encryption-key-not-real-0000"

// notifyChannels 真的库、真的写入与查询、真的发送；对面是本机的假服务器
type notifyChannels struct {
	t     *testing.T
	db    *database.DB
	h     *NotifyHandler
	slack *httptest.Server
	out   strings.Builder
	// secrets 存进库的凭据与收件人：库里那一列与接口的返回里都不许有
	secrets []string
}

func newNotifyChannels(t *testing.T, slack http.HandlerFunc) *notifyChannels {
	t.Helper()
	if err := repo.SetEncryptionKeys(channelsTestKey); err != nil {
		t.Fatal(err)
	}
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "master.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Conn.Close() })
	repo.Init(db, sqlite.NewDialect())

	// Webhook 只收 https：发送时认得假服务器的证书
	server := httptest.NewTLSServer(slack)
	t.Cleanup(server.Close)
	trusted := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = trusted })

	h := NewNotifyHandler(
		settingsquery.NewNotifyQuery(settingsquery.NotifyRepos{Policy: db.NotifyPolicy, Deliveries: db.NotifyDelivery, Receivers: db.NotifyReceiver, Rules: db.NotifyRule,
			Silences: db.NotifySilence, SMTP: db.NotifySMTP, AccountMails: db.AccountMail, Windows: db.MaintenanceWindows, Clusters: db.Cluster}, time.Now),
		operations.NewNotifyService(operations.NotifyRepos{Policy: db.NotifyPolicy, Receivers: db.NotifyReceiver, Rules: db.NotifyRule, Silences: db.NotifySilence, SMTP: db.NotifySMTP, Windows: db.MaintenanceWindows}, operations.RecentIdentity{}))
	alerts, err := notify.NewAlertManager(notify.Config{SMTP: db.NotifySMTP, Repos: pipeline.Repos{Policy: db.NotifyPolicy, Alerts: db.NotifyAlert, Deliveries: db.NotifyDelivery,
		Receivers: db.NotifyReceiver, Rules: db.NotifyRule, Silences: db.NotifySilence, Notices: db.NotifyNotice}})
	if err != nil {
		t.Fatal(err)
	}
	h.SetTester(alerts)
	return &notifyChannels{t: t, db: db, h: h, slack: server}
}

var recordedMoment = regexp.MustCompile(`20\d\d-\d\d-\d\dT\d\d:\d\d:\d\dZ|(Date: )[^\r\n]+|20\d\d-\d\d-\d\d \d\d:\d\d:\d\d UTC`)

// write 记一段；时刻与假服务器的端口每次都不同，换成固定的字
func (c *notifyChannels) write(format string, args ...any) {
	text := recordedMoment.ReplaceAllString(fmt.Sprintf(format, args...), "${1}<时刻>")
	c.out.WriteString(strings.ReplaceAll(text, strings.TrimPrefix(c.slack.URL, "https://"), "slack.test") + "\n")
}

func (c *notifyChannels) call(method, path, body string) *httptest.ResponseRecorder {
	c.t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /receivers", c.h.ListReceivers)
	mux.HandleFunc("POST /receivers", c.h.CreateReceiver)
	mux.HandleFunc("PUT /receivers/{id}", c.h.UpdateReceiver)
	mux.HandleFunc("POST /receivers/{id}/test", c.h.TestReceiver)
	mux.HandleFunc("GET /outline", c.h.GetOutline)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	for _, secret := range c.secrets {
		if strings.Contains(rec.Body.String(), secret) {
			c.t.Errorf("%s %s 的返回里有凭据 %q", method, path, secret)
		}
	}
	return rec
}

// record 调一次，记下标签、状态码与返回的原文
func (c *notifyChannels) record(label, method, path, body string) {
	c.t.Helper()
	rec := c.call(method, path, body)
	c.write("=== %s → %d ===\n%s", label, rec.Code, indented(c.t, rec.Body.Bytes()))
}

// stored 库里每一行的配置：那一列是密文，解开之后是什么
func (c *notifyChannels) stored(label string) {
	c.t.Helper()
	keyring, err := crypto.NewKeyring(channelsTestKey)
	if err != nil {
		c.t.Fatal(err)
	}
	rows, err := c.db.Conn.QueryContext(c.t.Context(), "SELECT id, type, config FROM notify_receivers ORDER BY id")
	if err != nil {
		c.t.Fatal(err)
	}
	defer rows.Close()
	c.write("=== 库里：%s ===", label)
	for rows.Next() {
		var id int64
		var kind, config string
		if err := rows.Scan(&id, &kind, &config); err != nil {
			c.t.Fatal(err)
		}
		for _, secret := range append([]string{"webhookUrl", "toAddresses"}, c.secrets...) {
			if strings.Contains(config, secret) {
				c.t.Errorf("接收人 %d 的配置没有加密：看得到 %q", id, secret)
			}
		}
		plain, err := keyring.Decrypt(config)
		if err != nil {
			plain = "解不开"
		}
		c.write("%d %s %s", id, kind, plain)
	}
}

func (c *notifyChannels) exec(query string, args ...any) {
	c.t.Helper()
	if _, err := c.db.Conn.ExecContext(c.t.Context(), query, args...); err != nil {
		c.t.Fatal(err)
	}
}

// 两种渠道各自：新建与修改时收什么、拒绝时说什么；库里存的是什么、是不是密文；接口给看什么；配不齐时两处各说什么；
// 测试消息与告警发出去的原文、发不出去时说什么，都与录下来的一样
func TestNotifyChannels_SameAsRecorded(t *testing.T) {
	slackSays, got := http.StatusOK, ""
	c := newNotifyChannels(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path + " " + r.Header.Get("Content-Type") + "\n" + string(body)
		w.WriteHeader(slackSays)
		if slackSays != http.StatusOK {
			fmt.Fprintf(w, "no_service https://%s%s", r.Host, r.URL.Path)
		}
	})
	const path = "/services/T000/B000/placeholder-not-real"
	webhook := c.slack.URL + path
	c.secrets = []string{webhook, "placeholder-not-real"}

	c.recordInput(webhook)
	c.recordUpdate(webhook)
	c.recordUnready()

	c.write("######## 发送")
	c.exec("DELETE FROM notify_receivers")
	slackID, emailID := "/receivers/101", "/receivers/102"
	for kind, body := range map[string]string{"slack": `{"name":"值班 <!channel> & co","type":"slack","slack":{"webhookUrl":"` + webhook + `"}}`,
		"email": `{"name":"值班 <邮件> & co","type":"email","email":{"toAddresses":["a@example.com","b@example.com"]}}`} {
		rec := c.call(http.MethodPost, "/receivers", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%d：%s", rec.Code, rec.Body)
		}
		c.exec("UPDATE notify_receivers SET id = ? WHERE type = ?", map[string]int{"slack": 101, "email": 102}[kind], kind)
	}
	mails := channeltest.StartSMTP(t)
	c.record("邮件，没有发件设置", http.MethodPost, emailID+"/test", "")
	if err := c.db.NotifySMTP.Save(t.Context(), &database.NotifySMTP{Host: "127.0.0.1", Port: mails.Port(), User: "sender@example.com", Password: "placeholder-password", FromAddress: "alerts@example.com"}); err != nil {
		t.Fatal(err)
	}
	c.secrets = append(c.secrets, "placeholder-password")
	c.record("Slack 测试消息", http.MethodPost, slackID+"/test", "")
	c.write("%s", got)
	c.record("邮件测试消息", http.MethodPost, emailID+"/test", "")
	// 正文编了码，里面有时刻：信头照原文记，正文记解开后的
	lastMail := func() string {
		all := mails.Mails()
		head, _, _ := strings.Cut(all[len(all)-1].Raw, "\r\n\r\n")
		return fmt.Sprintf("第 %d 封\n%s\n\n%s", len(all), strings.ReplaceAll(head, "\r\n", "\n"), all[len(all)-1].Body)
	}
	c.write("%s", lastMail())
	c.recordAlerts(func() string { return got + "\n" + lastMail() })
	slackSays = http.StatusNotFound
	c.record("Slack 不收", http.MethodPost, slackID+"/test", "")
	mails.Refuse(true)
	c.record("邮件服务器不收", http.MethodPost, emailID+"/test", "")
	c.slack.Close()
	c.record("Slack 连不上", http.MethodPost, slackID+"/test", "")

	goldenfile.Check(t, "testdata/notify_channels.golden", c.out.String(), *updateNotifyChannels, "go test . -run TestNotifyChannels_SameAsRecorded -update-notify-channels")
}

// recordInput 新建时填了什么、收不收
func (c *notifyChannels) recordInput(webhook string) {
	c.write("######## 新建")
	many := strings.Repeat(`"a@example.com",`, 50) + `"a@example.com"`
	for _, tt := range []struct{ label, body string }{
		{"Slack，没带配置", `"type":"slack"`},
		{"Slack，带的是邮件的配置", `"type":"slack","email":{"toAddresses":["a@example.com"]}`},
		{"Slack，空的配置", `"type":"slack","slack":{}`},
		{"Slack，地址太长", `"type":"slack","slack":{"webhookUrl":"https://hooks.example.com/` + strings.Repeat("x", 5000) + `"}`},
		{"Slack，不是地址", `"type":"slack","slack":{"webhookUrl":"not a url"}`},
		{"Slack，没有主机", `"type":"slack","slack":{"webhookUrl":"https:///services/x"}`},
		{"Slack，有控制字符", `"type":"slack","slack":{"webhookUrl":"https://hooks.example.com/\u0085x"}`},
		{"Slack，不是 https", `"type":"slack","slack":{"webhookUrl":"http://hooks.example.com/x"}`},
		{"Slack，带账号密码", `"type":"slack","slack":{"webhookUrl":"https://user:placeholder@hooks.example.com/x"}`},
		{"邮件，没带配置", `"type":"email"`},
		{"邮件，带的是 Slack 的配置", `"type":"email","slack":{"webhookUrl":"https://hooks.example.com/x"}`},
		{"邮件，空的配置", `"type":"email","email":{}`},
		{"邮件，没有收件人", `"type":"email","email":{"toAddresses":[]}`},
		{"邮件，收件人太多", `"type":"email","email":{"toAddresses":[` + many + `]}`},
		{"邮件，不是邮箱", `"type":"email","email":{"toAddresses":["a@example.com","not-mail"]}`},
		{"邮件，带显示名", `"type":"email","email":{"toAddresses":["Alice <alice@example.com>"]}`},
		{"邮件，带换行", `"type":"email","email":{"toAddresses":["a@example.com\r\nBcc: b@example.com"]}`},
		{"没写是哪一种", `"slack":{"webhookUrl":"https://hooks.example.com/x"}`},
		{"不认得的一种", `"type":"nobody"`},
		{"大小写不对", `"type":"Slack","slack":{"webhookUrl":"https://hooks.example.com/x"}`},
	} {
		c.record(tt.label, http.MethodPost, "/receivers", `{"name":"ops",`+tt.body+`}`)
	}
	c.record("没写名字，种类也不认得", http.MethodPost, "/receivers", `{"name":" ","type":"nobody"}`)
	c.record("Slack，填齐了", http.MethodPost, "/receivers", `{"name":"chat","type":"slack","slack":{"webhookUrl":"`+webhook+`"},"email":{"toAddresses":["x"]}}`)
	c.record("邮件，填齐了", http.MethodPost, "/receivers", `{"name":"mail","type":"email","enabled":false,"email":{"toAddresses":["a@example.com","b@example.com"]},"slack":{"webhookUrl":"x"}}`)
	c.stored("新建之后")
}

// recordUpdate 修改时留空的、换了种类的
func (c *notifyChannels) recordUpdate(webhook string) {
	c.write("######## 修改")
	const chat, mail = "/receivers/1", "/receivers/2"
	for _, tt := range []struct{ label, path, body string }{
		{"Slack，只改名字", chat, `{"name":"chat-2","type":"slack"}`},
		{"Slack，地址留空", chat, `{"name":"chat-2","type":"slack","slack":{"webhookUrl":""}}`},
		{"Slack，地址不对", chat, `{"name":"chat-2","type":"slack","slack":{"webhookUrl":"http://hooks.example.com/x"}}`},
		{"Slack，换地址", chat, `{"name":"chat-2","type":"slack","slack":{"webhookUrl":"` + webhook + `-2"}}`},
		{"邮件，只改名字、启用", mail, `{"name":"mail-2","type":"email","enabled":true}`},
		{"邮件，空的配置", mail, `{"name":"mail-2","type":"email","email":{}}`},
		{"邮件，换收件人", mail, `{"name":"mail-2","type":"email","email":{"toAddresses":["c@example.com"]}}`},
		{"改成不认得的一种", mail, `{"name":"mail-2","type":"nobody"}`},
		{"Slack 改成邮件，没带配置", chat, `{"name":"chat-2","type":"email"}`},
		{"Slack 改成邮件", chat, `{"name":"chat-2","type":"email","email":{"toAddresses":["d@example.com"]}}`},
		{"邮件改成 Slack，没带地址", mail, `{"name":"mail-2","type":"slack","slack":{}}`},
		{"邮件改成 Slack", mail, `{"name":"mail-2","type":"slack","slack":{"webhookUrl":"` + webhook + `"}}`},
	} {
		c.record(tt.label, http.MethodPut, tt.path, tt.body)
		c.stored(tt.label)
	}
	c.record("列表", http.MethodGet, "/receivers", "")
}

// recordUnready 库里的配置没了、解不开、读不懂，与不认得的一种
func (c *notifyChannels) recordUnready() {
	c.write("######## 配不齐")
	keyring, err := crypto.NewKeyring(channelsTestKey)
	if err != nil {
		c.t.Fatal(err)
	}
	c.exec("DELETE FROM notify_receivers")
	ids := []int64{}
	for i, tt := range []struct{ kind, plain string }{
		{"slack", ""}, {"slack", "garbage"}, {"slack", `{"webhookUrl":""}`}, {"slack", `{"webhookUrl":5}`}, {"slack", `null`}, {"slack", `not json`},
		{"email", ""}, {"email", "garbage"}, {"email", `{"toAddresses":null}`}, {"email", `{"toAddresses":"a"}`}, {"email", `{"toAddresses":["a@example.com"],"smtpHost":"old.example.com"}`},
		{"nobody", ""}, {"nobody", `{"webhookUrl":"https://hooks.example.com/x"}`},
	} {
		id, config := int64(i+1), tt.plain
		if config != "" && config != "garbage" {
			if config, err = keyring.Encrypt(tt.plain); err != nil {
				c.t.Fatal(err)
			}
		}
		c.exec("INSERT INTO notify_receivers (id, name, type, enabled, config, created_at, updated_at) VALUES (?, ?, ?, 1, ?, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')",
			id, fmt.Sprintf("%d-%s-%s", id, tt.kind, tt.plain), tt.kind, config)
		ids = append(ids, id)
	}
	policy, err := c.db.NotifyPolicy.Get(c.t.Context())
	if err != nil {
		c.t.Fatal(err)
	}
	policy.DefaultReceiverIDs = ids
	if err := c.db.NotifyPolicy.Save(c.t.Context(), policy); err != nil {
		c.t.Fatal(err)
	}
	c.record("列表", http.MethodGet, "/receivers", "")
	c.recordOutline()
	for _, id := range ids {
		c.record(fmt.Sprintf("测试发送 %d", id), http.MethodPost, fmt.Sprintf("/receivers/%d/test", id), "")
	}
	for _, id := range ids {
		kind := map[bool]string{true: "slack", false: "email"}[id <= 6]
		c.record(fmt.Sprintf("只改名字 %d", id), http.MethodPut, fmt.Sprintf("/receivers/%d", id), fmt.Sprintf(`{"name":"renamed-%d","type":"%s"}`, id, kind))
	}
	c.stored("只改名字之后")
}

// recordOutline 「现在会通知什么」里每个接收人收不收得到、差在哪里
func (c *notifyChannels) recordOutline() {
	rec := c.call(http.MethodGet, "/outline", "")
	var got struct{ Data model.NotifyOutline }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Data.Topics) == 0 || len(got.Data.Topics[0].Paths) == 0 {
		c.t.Fatalf("%v：%s", err, rec.Body)
	}
	c.write("=== 现在会通知什么 → %d ===", rec.Code)
	for _, r := range got.Data.Topics[0].Paths[0].Receivers {
		c.write("%+v", r)
	}
}

// recordAlerts 一条、几条合成一条、太长的告警与一条说明，写成两种渠道各自的样子，再真的发出去
func (c *notifyChannels) recordAlerts(sent func() string) {
	c.write("######## 正文")
	renderer, err := template.NewAlertRenderer("https://atlhyper.example.com", nil, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	now := time.Date(2026, 11, 15, 12, 5, 0, 0, time.UTC)
	item := func(n int, summary string) template.Item {
		return template.Item{Kind: alert.KindFiring, Alert: alert.Alert{
			Fingerprint: fmt.Sprintf("incident:inc-%d", n), Source: alert.SourceIncident, ClusterID: "prod", Severity: alert.SeverityHigh, Status: alert.StatusFiring, Kind: alert.KindFiring,
			Title: "风险异常", Summary: summary, StartsAt: now.Add(-65 * time.Minute),
			Labels:  map[string]string{alert.LabelSubject: fmt.Sprintf("shop/deployment/api-%d", n), alert.LabelSubjectType: "deployment"},
			Details: map[string]string{alert.DetailIncidentID: fmt.Sprintf("inc-%d", n), alert.DetailRootCause: "shop/pod/api-7d9f", alert.DetailRecurrence: "2"},
		}}
	}
	many := []template.Item{}
	for i := range 22 {
		many = append(many, item(i, strings.Repeat("长", 300)))
	}
	sender := channel.NewReceiverSender(c.db.NotifySMTP)
	receivers := map[string]int64{"slack": 101, "email": 102}
	for _, kind := range []string{"slack", "email", "nobody", ""} {
		for _, tt := range []struct {
			label string
			items []template.Item
		}{
			{"一条", []template.Item{item(1, "<!channel> 看 <https://x.example.com|这里> & *粗* `码`\n第二行")}},
			{"两条", []template.Item{item(1, "a < b & c > d"), item(2, "第二件")}},
			{"太长", many},
			{"没有", nil},
		} {
			message, err := renderer.Render(kind, tt.items, now)
			c.rendered(kind+" "+tt.label, message, err)
			if err == nil && tt.label == "一条" {
				receiver, err := c.db.NotifyReceiver.GetByID(c.t.Context(), receivers[kind])
				if err == nil {
					err = sender.Send(c.t.Context(), receiver, message)
				}
				if err != nil {
					c.t.Fatal(err)
				}
			}
		}
		message, err := renderer.RenderNotice(kind, &alert.Notice{Kind: aiops.ActivityClaimed, ClusterID: "prod", IncidentID: "inc-1", Subject: "shop/deployment/api", CreatedAt: now,
			Details: map[string]string{alert.NoticeDetailActor: "Alice <!here>", alert.NoticeDetailNote: "第一行 <b>\n" + strings.Repeat("长 & ", 500)}}, now)
		c.rendered(kind+" 说明", message, err)
	}
	c.write("=== 一条，真的发出去 ===\n%s", sent())
}

func (c *notifyChannels) rendered(label string, message *channel.Message, err error) {
	if err != nil {
		c.write("=== %s → %v ===", label, err)
		return
	}
	c.write("=== %s（%s，%s） ===\n标题：%s\n%s", label, message.Format, message.Language, message.Subject, message.Body)
}
