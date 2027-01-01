package email

import (
	"context"
	"crypto/x509"
	"testing"

	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/notify/channel/channeltest"
)

// 要求加密时：两种加密方式都寄得出去；对方不给加密、证书不认得的一律不寄，密码也没有明文交出去过
func TestEmailNotifier_RequiresTLS(t *testing.T) {
	if port := NewNotifier(SendConfig{}).startTLSPort; port != 587 {
		t.Errorf("先明文连接再升级的端口是 %d，应为 587", port)
	}
	for _, c := range []struct {
		name       string
		start      func(t testing.TB) (*channeltest.SMTPServer, *x509.CertPool)
		submission bool // 约定先明文连接、再升级的那个端口（587）
		distrust   bool
		wantKind   string
	}{
		{name: "587：升级成加密的再登录", start: channeltest.StartSTARTTLS, submission: true},
		{name: "别的端口：一连上就是加密的", start: channeltest.StartTLS},
		{name: "587，对方不给加密", start: plainSMTP, submission: true, wantKind: channel.SendErrorConfig},
		{name: "别的端口，对方不加密", start: plainSMTP, wantKind: channel.SendErrorOther},
		{name: "587，证书不认得", start: channeltest.StartSTARTTLS, submission: true, distrust: true, wantKind: channel.SendErrorUnreachable},
		{name: "别的端口，证书不认得", start: channeltest.StartTLS, distrust: true, wantKind: channel.SendErrorOther},
	} {
		t.Run(c.name, func(t *testing.T) {
			server, trust := c.start(t)
			notifier := NewNotifier(SendConfig{SMTPHost: "127.0.0.1", SMTPPort: server.Port(), SMTPUser: "placeholder-smtp-user", SMTPPassword: "placeholder-smtp-password",
				UseTLS: true, FromAddress: "noreply@example.com", ToAddresses: []string{"alice@example.com"}})
			if c.submission {
				notifier.startTLSPort = server.Port()
			}
			if !c.distrust {
				notifier.rootCAs = trust
			}
			err := notifier.Send(context.Background(), &channel.Message{Subject: "s", Body: "b"})
			if got := channel.ErrorKindOf(err); got != c.wantKind {
				t.Errorf("没寄成的类别 %q，应为 %q（%v）", got, c.wantKind, err)
			}
			if got, want := len(server.Mails()), map[bool]int{true: 1}[c.wantKind == ""]; got != want {
				t.Errorf("收到 %d 封，应为 %d", got, want)
			}
			if n := server.AuthsInClear(); n != 0 {
				t.Errorf("明文登录了 %d 次", n)
			}
		})
	}
}

func plainSMTP(t testing.TB) (*channeltest.SMTPServer, *x509.CertPool) {
	return channeltest.StartSMTP(t), nil
}
