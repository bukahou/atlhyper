package atlhyper_master_v2

import (
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master/notify/notifier"
	"AtlHyper/atlhyper_master/notify/notifier/channel"
	"AtlHyper/atlhyper_master/notify/notifier/channel/channeltest"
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

// 部署配置给的几项写得不对：起不来，写明是哪个变量、不写值，也还没有建库
func TestOpenMainDatabase_DeployedMailServerWrittenWrong(t *testing.T) {
	for variable, change := range map[string]func(*config.SMTPConfig){
		"MASTER_SMTP_HOST":     func(c *config.SMTPConfig) { c.Host = "https://smtp.example.com/x" },
		"MASTER_SMTP_PORT":     func(c *config.SMTPConfig) { c.Port = 0 },
		"MASTER_SMTP_USERNAME": func(c *config.SMTPConfig) { c.Username = "placeholder\x00user" },
		"MASTER_SMTP_PASSWORD": func(c *config.SMTPConfig) { c.Password = deployedPassword + "\n" },
		"MASTER_SMTP_FROM":     func(c *config.SMTPConfig) { c.From = "AtlHyper <noreply@example.com>" },
	} {
		path := filepath.Join(t.TempDir(), "master.db")
		cfg := mainDBConfig(path, mainDBKeyA)
		cfg.SMTP = deployedMail(587)
		change(&cfg.SMTP)
		_, err := openMainDBForTest(t, cfg)
		if err == nil || !strings.Contains(err.Error(), variable+":") {
			t.Errorf("%s：%v", variable, err)
			continue
		}
		for _, value := range []string{cfg.SMTP.Host, cfg.SMTP.Username, deployedPassword, cfg.SMTP.From} {
			if strings.Contains(err.Error(), value) {
				t.Errorf("%s：把值写进了报错：%v", variable, err)
			}
		}
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s：没核对完就建了库：%v", variable, err)
		}
	}
}

// 给了就换成那一份，加密一律要求；启动日志写明从哪里寄，没有用户名与密码。去掉之后回到网页上存的那一份
func TestOpenMainDatabase_DeployedMailServer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	db, err := openMainDBKeepOpen(t, mainDBConfig(path, mainDBKeyA))
	if err != nil {
		t.Fatal(err)
	}
	stored := database.NotifySMTP{Host: "stored.example.com", Port: 465, User: "ops@example.com", Password: "stored-placeholder", TLS: true}
	if err := db.NotifySMTP.Save(t.Context(), &stored); err != nil {
		t.Fatal(err)
	}
	db.Conn.Close()

	_, logs := loggertest.CaptureExport(t)
	cfg := mainDBConfig(path, mainDBKeyA)
	cfg.SMTP = deployedMail(2525)
	db, err = openMainDBKeepOpen(t, cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := database.NotifySMTP{Host: "127.0.0.1", Port: 2525, User: deployedUser, Password: deployedPassword, TLS: true, FromAddress: deployedFrom, Deployed: true}
	if got, err := db.NotifySMTP.Get(t.Context()); err != nil || *got != want {
		t.Errorf("应是部署配置给的那一份（%v）", err)
	}
	if text := logs.String(); !strings.Contains(text, "host=127.0.0.1 port=2525 from="+deployedFrom) || strings.Contains(text, deployedUser) || strings.Contains(text, deployedPassword) {
		t.Errorf("启动日志：%s", text)
	}
	db.Conn.Close()

	db, err = openMainDBForTest(t, mainDBConfig(path, mainDBKeyA))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := db.NotifySMTP.Get(t.Context()); err != nil || got == nil || got.Host != stored.Host || got.Password != stored.Password || got.Deployed {
		t.Errorf("去掉之后应回到存着的那一份：%v", err)
	}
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

	alerts, err := notifier.NewAlertManager(notifierConfig(r.config, r.db, nil, nil, nil, nil, nil, nil, nil, time.UTC, writinglang.NewWritingLanguageSettings(r.db.Settings)))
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
