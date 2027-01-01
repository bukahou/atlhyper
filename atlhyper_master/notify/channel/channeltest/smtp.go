// Package channeltest 测试里的假发件服务器：收下的信拆好了给测试看，也可以让它拒收。
package channeltest

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"mime"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Mail 收下的一封信
type Mail struct {
	To       string // 信封上的收件人
	Subject  string
	Body     string
	Language string // Content-Language
	Raw      string // 收到的原文：信头与编了码的正文
}

// SMTPServer 只听本机
type SMTPServer struct {
	listener net.Listener
	startTLS *tls.Config // 连上之后可以用 STARTTLS 加密；nil = 不提供
	mu       sync.Mutex
	mails    []Mail
	refusing bool
	inClear  int
	conns    sync.WaitGroup
}

// StartSMTP 不加密的（发信那一侧只在本机地址上才肯这样交密码）。测试结束时停掉
func StartSMTP(t testing.TB) *SMTPServer {
	t.Helper()
	return start(t, &SMTPServer{listener: listenLocal(t)})
}

// StartSTARTTLS 连上之后用 STARTTLS 加密的；trust 是认得它的证书要的
func StartSTARTTLS(t testing.TB) (s *SMTPServer, trust *x509.CertPool) {
	t.Helper()
	config, trust := localCertificate(t)
	return start(t, &SMTPServer{listener: listenLocal(t), startTLS: config}), trust
}

// StartTLS 一连上就是 TLS 的；trust 同上
func StartTLS(t testing.TB) (s *SMTPServer, trust *x509.CertPool) {
	t.Helper()
	config, trust := localCertificate(t)
	return start(t, &SMTPServer{listener: tls.NewListener(listenLocal(t), config)}), trust
}

func listenLocal(t testing.TB) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return listener
}

// localCertificate 给 127.0.0.1 的证书：借标准库测试服务器自带的那一张
func localCertificate(t testing.TB) (*tls.Config, *x509.CertPool) {
	t.Helper()
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	trust := x509.NewCertPool()
	trust.AddCert(server.Certificate())
	return &tls.Config{Certificates: server.TLS.Certificates}, trust
}

func start(t testing.TB, s *SMTPServer) *SMTPServer {
	listener := s.listener
	s.conns.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			s.conns.Go(func() { s.serve(conn) })
		}
	})
	t.Cleanup(func() { listener.Close(); s.conns.Wait() })
	return s
}

// Port 它听的端口（地址是 127.0.0.1）
func (s *SMTPServer) Port() int { return s.listener.Addr().(*net.TCPAddr).Port }

// Refuse 从现在起收件人一律拒收（或恢复）
func (s *SMTPServer) Refuse(refuse bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusing = refuse
}

// Mails 到现在收下的全部
func (s *SMTPServer) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Mail(nil), s.mails...)
}

// AuthsInClear 没加密就交过来的登录有几次
func (s *SMTPServer) AuthsInClear() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inClear
}

func (s *SMTPServer) serve(conn net.Conn) {
	defer func() { conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	reader := bufio.NewReader(conn)
	say := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
	say("220 fake ready")
	var to string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		switch verb, rest, _ := strings.Cut(strings.TrimSpace(line), " "); strings.ToUpper(verb) {
		case "EHLO", "HELO":
			say("250-fake")
			if _, encrypted := conn.(*tls.Conn); s.startTLS != nil && !encrypted {
				say("250-STARTTLS")
			}
			say("250 AUTH PLAIN")
		case "STARTTLS":
			say("220 go on")
			conn = tls.Server(conn, s.startTLS)
			reader = bufio.NewReader(conn)
		case "AUTH":
			if _, encrypted := conn.(*tls.Conn); !encrypted {
				s.mu.Lock()
				s.inClear++
				s.mu.Unlock()
			}
			say("235 ok")
		case "RCPT":
			s.mu.Lock()
			refusing := s.refusing
			s.mu.Unlock()
			if refusing {
				say("550 no such mailbox " + rest)
				continue
			}
			_, address, _ := strings.Cut(rest, "<")
			to, _, _ = strings.Cut(address, ">")
			say("250 ok")
		case "DATA":
			say("354 go on")
			var message strings.Builder
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				message.WriteString(strings.TrimPrefix(line, "."))
			}
			s.mu.Lock()
			s.mails = append(s.mails, parseMail(to, message.String()))
			s.mu.Unlock()
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func parseMail(to, message string) Mail {
	head, body, _ := strings.Cut(message, "\r\n\r\n")
	m := Mail{To: to, Raw: message}
	for _, line := range strings.Split(head, "\r\n") {
		name, value, _ := strings.Cut(line, ": ")
		switch name {
		case "Subject":
			m.Subject, _ = new(mime.WordDecoder).DecodeHeader(value)
		case "Content-Language":
			m.Language = value
		}
	}
	decoded, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(body, "\r\n", ""))
	m.Body = strings.ReplaceAll(string(decoded), "\r\n", "\n")
	return m
}
