package atlhyper_master

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/notify/channel/channeltest"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/self/writinglang"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/common/logger/loggertest"
)

const (
	deployedUser     = "placeholder-smtp-user"
	deployedPassword = "placeholder-smtp-password"
	deployedFrom     = "noreply@example.com"
)

func deployedMail(port int) config.SMTPConfig {
	return config.SMTPConfig{Host: "127.0.0.1", Port: config.SMTPPort(port), Username: deployedUser, Password: deployedPassword, From: deployedFrom}
}

// tlsOnly 只看连上来的第一下是不是要加密，看完就断开
type tlsOnly struct {
	port   int
	hellos chan bool
}

func listenTLSOnly(t *testing.T) *tlsOnly {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	s := &tlsOnly{port: listener.Addr().(*net.TCPAddr).Port, hellos: make(chan bool, 16)}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			first := make([]byte, 1)
			n, _ := conn.Read(first)
			s.hellos <- n == 1 && first[0] == 0x16 // TLS 的握手记录
			conn.Close()
		}
	}()
	return s
}

// 验证码与告警的邮件都从部署配置给的那一台寄、一上来就加密；网页上存过的那一台一封都没收到。
// 没寄成的记录与日志里没有用户名、密码
func TestDeployedMailServer_SendsEverything(t *testing.T) {
	_, logs := loggertest.CaptureExport(t)
	deployed := listenTLSOnly(t)
	r := newMailRigOn(t, func(cfg *config.AppConfig) { cfg.SMTP = deployedMail(deployed.port) })
	r.named("alice")
	r.exec(`UPDATE users SET email = 'alice@example.com', email_verified = 1 WHERE username = 'alice'`)
	r.tab().startPassword("alice@example.com").want("网页上什么都没配，照样能要码", 202, "")
	r.settle()

	alerts, err := notify.NewAlertManager(notifierConfig(r.config, r.db, nil, nil, nil, nil, nil, nil, nil, time.UTC, writinglang.NewWritingLanguageSettings(r.db.Settings)))
	if err != nil {
		t.Fatal(err)
	}
	receiver := &database.NotifyReceiver{Name: "ops", Type: database.NotifyReceiverEmail, Enabled: true, Email: &database.EmailConfig{ToAddresses: []string{"ops@example.com"}}}
	if err := r.db.NotifyReceiver.Create(t.Context(), receiver); err != nil {
		t.Fatal(err)
	}
	if err := alerts.TestReceiver(t.Context(), receiver.ID); err == nil || errors.Is(err, channel.ErrSMTPNotConfigured) {
		t.Errorf("告警的邮件应寄到这一台（它不收）：%v", err)
	}

	for _, what := range []string{"验证码", "告警的邮件"} {
		select {
		case encrypted := <-deployed.hellos:
			if !encrypted {
				t.Errorf("%s：没有加密就开始说话", what)
			}
		default:
			t.Errorf("%s：没有连这一台", what)
		}
	}
	if mails := r.smtp.Mails(); len(mails) != 0 {
		t.Errorf("网页上存过的那一台不该收到：%+v", mails)
	}
	mails, err := r.db.AccountMail.ListRecent(t.Context(), 5)
	if err != nil || len(mails) != 1 || mails[0].Status != database.AccountMailFailed {
		t.Errorf("没寄成要记一笔：%+v %v", mails, err)
	}
	if text := logs.String(); !strings.Contains(text, "没寄成") || strings.Contains(text, deployedUser) || strings.Contains(text, deployedPassword) {
		t.Errorf("日志：%s", text)
	}
}

// 网页上只能看：看得到服务器、端口、发件地址与最近寄成没有，没有用户名；刚登录的管理员来改也是 409，不先要他确认是本人。
// 库里存过的那一行不动；审计里记着想改成什么，没有他填的用户名与密码
func TestDeployedMailServer_CannotBeChanged(t *testing.T) {
	deployed := listenTLSOnly(t)
	r := newMailRigOn(t, func(cfg *config.AppConfig) { cfg.SMTP = deployedMail(deployed.port) })
	stored := r.storedMailServer()
	r.exec(`UPDATE users SET role = 3 WHERE id = ?`, r.named("boss"))
	boss := r.tab()
	boss.login("boss", alicePassword).want("登录", 200, "")
	r.exec(`UPDATE auth_sessions SET authenticated_at = '2026-01-01T00:00:00Z'`)

	var body struct{ Data model.NotifySMTP }
	answer := boss.send(http.MethodGet, "/api/v2/notify/smtp", "").want("看", 200, "").into(&body)
	if d := body.Data; !d.FromDeployment || !d.Configured || d.Host != "127.0.0.1" || d.Port != deployed.port || d.FromAddress != deployedFrom || !d.TLS || d.User != "" || d.UpdatedAt != nil {
		t.Errorf("%s", answer.raw)
	}
	if strings.Contains(answer.raw, deployedUser) || strings.Contains(answer.raw, deployedPassword) {
		t.Errorf("响应里有凭据：%s", answer.raw)
	}

	refused := boss.send(http.MethodPut, "/api/v2/notify/smtp", `{"host":"other.example.com","port":465,"user":"`+deployedUser+`","password":"`+deployedPassword+`","tls":true,"fromAddress":""}`).want("改", 409, "mail_server_deployed")
	if strings.Contains(refused.raw, deployedUser) || strings.Contains(refused.raw, deployedPassword) {
		t.Errorf("响应里有凭据：%s", refused.raw)
	}
	if now := r.storedMailServer(); now != stored {
		t.Error("库里存过的那一行被动过")
	}
	if !r.auditHas(func(l *database.AuditLog) bool {
		return l.Resource == "notify_smtp" && !l.Success && l.ErrorMessage == "mail_server_deployed" && strings.Contains(l.RequestBody, "other.example.com") &&
			!strings.Contains(l.RequestBody, deployedUser) && !strings.Contains(l.RequestBody, deployedPassword)
	}) {
		t.Error("审计里没有这一条，或带着凭据")
	}
}

// newMailRigOn 同 newMailRig，发件设置由部署配置给；库里另存着网页上填过的一份（r.smtp 那一台）
func newMailRigOn(t *testing.T, configure func(*config.AppConfig)) *mailRig {
	t.Helper()
	if err := repo.SetEncryptionKeys(localaccountstest.RootKey); err != nil {
		t.Fatal(err)
	}
	r := &mailRig{externalLoginRig: newLocalRig(t, configure), smtp: channeltest.StartSMTP(t)}
	before := &database.DB{Conn: r.db.Conn}
	repo.Init(before, sqlite.NewDialect())
	if err := before.NotifySMTP.Save(t.Context(), &database.NotifySMTP{Host: "127.0.0.1", Port: r.smtp.Port(), User: "atlhyper@example.com", Password: "stored-placeholder"}); err != nil {
		t.Fatal(err)
	}
	return r
}

// storedMailServer 库里那一行的原样
func (r *mailRig) storedMailServer() (row string) {
	r.t.Helper()
	if err := r.db.Conn.QueryRow(`SELECT config || ' ' || updated_at FROM notify_smtp`).Scan(&row); err != nil {
		r.t.Fatal(err)
	}
	return row
}
