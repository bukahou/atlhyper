// Package channeltest 测试里的假发件服务器：收下的信拆好了给测试看，也可以让它拒收。
package channeltest

import (
	"bufio"
	"encoding/base64"
	"mime"
	"net"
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
}

// SMTPServer 只听本机、不加密（发信那一侧只在本机地址上才肯这样交密码）
type SMTPServer struct {
	listener net.Listener
	mu       sync.Mutex
	mails    []Mail
	refusing bool
	conns    sync.WaitGroup
}

// StartSMTP 测试结束时停掉
func StartSMTP(t testing.TB) *SMTPServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &SMTPServer{listener: listener}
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

func (s *SMTPServer) serve(conn net.Conn) {
	defer conn.Close()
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
			say("250 AUTH PLAIN")
		case "AUTH":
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
	m := Mail{To: to}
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
