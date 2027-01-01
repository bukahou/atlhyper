package channel_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"net"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/notify/channel"
	"AtlHyper/atlhyper_master/notify/channel/email"
	"AtlHyper/atlhyper_master/store/database"
)

// echoingSMTP 把登录那一行（与解开后的用户名）原样写进报错的发件服务器
func echoingSMTP(t *testing.T) (port int) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				reader := bufio.NewReader(conn)
				_, _ = conn.Write([]byte("220 fake ready\r\n"))
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimSpace(line)
					encoded, isAuth := strings.CutPrefix(line, "AUTH PLAIN ")
					if !isAuth {
						_, _ = conn.Write([]byte("250-fake\r\n250 AUTH PLAIN\r\n"))
						continue
					}
					decoded, _ := base64.StdEncoding.DecodeString(encoded)
					user := strings.Split(string(decoded), "\x00")[1]
					_, _ = conn.Write([]byte("535 authentication failed for " + user + " (" + line + ")\r\n"))
				}
			}()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port
}

// 发件服务器把登录那一行写进报错时，密码与它的编码都不会带出来；用户名由部署配置给的也算凭据，网页上填的照旧看得到
func TestReceiverSender_ErrorsDoNotContainCredentials(t *testing.T) {
	const user, password = "placeholder-smtp-user", "placeholder-smtp-password"
	encoded := base64.StdEncoding.EncodeToString([]byte("\x00" + user + "\x00" + password))
	receiver := &database.NotifyReceiver{Type: "email", Config: email.Config{ToAddresses: []string{"a@example.com"}}.Stored()}
	for _, deployed := range []bool{true, false} {
		settings := &database.NotifySMTP{Host: "127.0.0.1", Port: echoingSMTP(t), User: user, Password: password, FromAddress: "noreply@example.com", Deployed: deployed}
		err := channel.NewReceiverSender(&fakeSMTPReader{settings: settings}).Send(context.Background(), receiver, &channel.Message{Subject: "s", Body: "b"})
		if channel.ErrorKindOf(err) != channel.SendErrorAuth || !strings.Contains(err.Error(), "authentication failed") {
			t.Fatalf("应是认证没过，服务器说的话还在：%v", err)
		}
		if strings.Contains(err.Error(), password) || strings.Contains(err.Error(), encoded) {
			t.Errorf("deployed=%v：报错里有密码：%v", deployed, err)
		}
		if strings.Contains(err.Error(), user) == deployed {
			t.Errorf("deployed=%v：报错里有没有用户名不对：%v", deployed, err)
		}
	}
}
