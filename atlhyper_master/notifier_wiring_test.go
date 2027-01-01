package atlhyper_master

import (
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/notify/channel/channeltest"
	"AtlHyper/atlhyper_master/notify/channel/email"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/self/writinglang"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/wiring"
	"AtlHyper/common/logger/loggertest"
)

// 告警的邮件从部署配置给的那一台寄、一上来就加密；网页上存过的那一台一封都没收到，日志里没有用户名、密码。
// 验证码从哪一台寄，由 wiring 的 TestDeployedMailServer_SendsAccountMail 守着
func TestDeployedMailServer_SendsAlerts(t *testing.T) {
	const user, password, from = "placeholder-smtp-user", "placeholder-smtp-password", "noreply@example.com"
	cfg := &config.AppConfig{}
	cfg.Database.Type, cfg.Database.Path = "sqlite", filepath.Join(t.TempDir(), "master.db")
	cfg.Encryption.Key, cfg.JWT.SecretKey = localaccountstest.RootKey, "jwt-placeholder-not-real-0123456789abcdef"
	open := func() *database.DB {
		t.Helper()
		db, _, err := wiring.OpenMainDatabase(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	stored := channeltest.StartSMTP(t)
	before := open()
	if err := before.NotifySMTP.Save(t.Context(), &database.NotifySMTP{Host: "127.0.0.1", Port: stored.Port(), User: "atlhyper@example.com", Password: "stored-placeholder"}); err != nil {
		t.Fatal(err)
	}
	if err := before.Conn.Close(); err != nil {
		t.Fatal(err)
	}

	// 只看连上来的第一下是不是要加密，看完就断开
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	hellos := make(chan bool, 16)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			first := make([]byte, 1)
			n, _ := conn.Read(first)
			hellos <- n == 1 && first[0] == 0x16 // TLS 的握手记录
			conn.Close()
		}
	}()

	_, logs := loggertest.CaptureExport(t)
	cfg.SMTP = config.SMTPConfig{Host: "127.0.0.1", Port: config.SMTPPort(listener.Addr().(*net.TCPAddr).Port), Username: user, Password: password, From: from}
	db := open()
	defer db.Conn.Close()
	alerts, err := notify.NewAlertManager(notifierConfig(cfg, db, nil, nil, nil, nil, nil, nil, nil, time.UTC, writinglang.NewWritingLanguageSettings(db.Settings)))
	if err != nil {
		t.Fatal(err)
	}
	receiver := &database.NotifyReceiver{Name: "ops", Type: email.Type, Enabled: true, Config: email.Config{ToAddresses: []string{"ops@example.com"}}.Stored()}
	if err := db.NotifyReceiver.Create(t.Context(), receiver); err != nil {
		t.Fatal(err)
	}
	if err := alerts.TestReceiver(t.Context(), receiver.ID); err == nil || errors.Is(err, channel.ErrSMTPNotConfigured) {
		t.Errorf("告警的邮件应寄到这一台（它不收）：%v", err)
	}
	select {
	case encrypted := <-hellos:
		if !encrypted {
			t.Error("没有加密就开始说话")
		}
	default:
		t.Error("没有连这一台")
	}
	if mails := stored.Mails(); len(mails) != 0 {
		t.Errorf("网页上存过的那一台不该收到：%+v", mails)
	}
	if text := logs.String(); !strings.Contains(text, "from="+from) || strings.Contains(text, user) || strings.Contains(text, password) {
		t.Errorf("日志：%s", text)
	}
}
