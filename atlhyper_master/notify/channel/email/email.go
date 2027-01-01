// 发送器（SMTP）
package email

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/notify/channel"
)

const (
	// smtpDialTimeout 建立连接的超时
	smtpDialTimeout = 10 * time.Second
	// smtpTotalTimeout 一次发送（连接 + 握手 + 认证 + 投递）的整体超时
	smtpTotalTimeout = 30 * time.Second
	// smtpSubmissionPort 587 端口约定先明文连接、再用 STARTTLS 升级；其余端口开启 TLS 时直接走 TLS
	smtpSubmissionPort = 587
	// mailBodyLineLength base64 正文每行的字符数（RFC 2045 上限 76）
	mailBodyLineLength = 76
)

// SendConfig 寄一封信要的：全局发件设置与这个接收人的收件人
type SendConfig struct {
	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	UseTLS       bool
	FromAddress  string // 空 = 使用 SMTPUser
	ToAddresses  []string
}

// Notifier Email 通知器
type Notifier struct {
	config       SendConfig
	dialTimeout  time.Duration
	totalTimeout time.Duration
	// startTLSPort 先明文连接再升级的端口；rootCAs 认哪些证书，nil = 系统的。测试里换掉
	startTLSPort int
	rootCAs      *x509.CertPool
}

// NewNotifier 创建 Email 通知器
func NewNotifier(config SendConfig) *Notifier {
	return &Notifier{config: config, dialTimeout: smtpDialTimeout, totalTimeout: smtpTotalTimeout, startTLSPort: smtpSubmissionPort}
}

// Name 返回通知器名称
func (e *Notifier) Name() string {
	return Type
}

// Send 发送邮件。连接与整体各有超时；调用方的 ctx 更早到期时以它为准
func (e *Notifier) Send(ctx context.Context, msg *channel.Message) error {
	deadline := time.Now().Add(e.totalTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	err := e.deliver(ctx, deadline, e.buildMailMessage(msg, time.Now()))
	if err != nil {
		// 认证失败等报错来自对端，理论上不带密码；这里再兜一层（类别在丢掉链之前判好）
		return channel.SendFailure(channel.ErrorKindOf(err), errors.New(channel.ScrubSecrets(err.Error(), e.config.SMTPPassword)))
	}
	return nil
}

// deliver 完成一次 SMTP 对话
func (e *Notifier) deliver(ctx context.Context, deadline time.Time, message string) error {
	address := net.JoinHostPort(e.config.SMTPHost, strconv.Itoa(e.config.SMTPPort))
	tlsConfig := &tls.Config{ServerName: e.config.SMTPHost, MinVersion: tls.VersionTLS12, RootCAs: e.rootCAs}
	dialer := &net.Dialer{Timeout: e.dialTimeout}
	implicitTLS := e.config.UseTLS && e.config.SMTPPort != e.startTLSPort

	var conn net.Conn
	var err error
	if implicitTLS {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsConfig}).DialContext(ctx, "tcp", address)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return fmt.Errorf("SMTP connect: %w", err)
	}
	defer conn.Close()
	// 之后的每一步读写都受整体超时约束：对端不回话时不会一直挂着
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("SMTP set deadline: %w", err)
	}

	client, err := smtp.NewClient(conn, e.config.SMTPHost)
	if err != nil {
		return channel.SendFailure(unreachableUnlessTimeout(err), fmt.Errorf("SMTP handshake: %w", err))
	}
	defer client.Close()

	if !implicitTLS {
		supportsStartTLS, _ := client.Extension("STARTTLS")
		switch {
		case supportsStartTLS:
			if err := client.StartTLS(tlsConfig); err != nil {
				return channel.SendFailure(unreachableUnlessTimeout(err), fmt.Errorf("STARTTLS: %w", err))
			}
		case e.config.UseTLS:
			return channel.SendFailure(channel.SendErrorConfig, errors.New("the SMTP server does not offer STARTTLS, but TLS is required"))
		}
	}

	// PlainAuth 自身拒绝在未加密的非本机连接上发送密码
	auth := smtp.PlainAuth("", e.config.SMTPUser, e.config.SMTPPassword, e.config.SMTPHost)
	if err := client.Auth(auth); err != nil {
		return channel.SendFailure(channel.SendErrorAuth, fmt.Errorf("SMTP AUTH: %w", err))
	}
	if err := client.Mail(e.fromAddress()); err != nil {
		return channel.SendFailure(rejectedUnlessNet(err), fmt.Errorf("SMTP MAIL FROM: %w", err))
	}
	for _, recipient := range e.config.ToAddresses {
		if err := client.Rcpt(recipient); err != nil {
			return channel.SendFailure(rejectedUnlessNet(err), fmt.Errorf("SMTP RCPT TO %s: %w", recipient, err))
		}
	}
	writer, err := client.Data()
	if err != nil {
		return channel.SendFailure(rejectedUnlessNet(err), fmt.Errorf("SMTP DATA: %w", err))
	}
	if _, err := writer.Write([]byte(message)); err != nil {
		return channel.SendFailure(rejectedUnlessNet(err), fmt.Errorf("SMTP write body: %w", err))
	}
	if err := writer.Close(); err != nil {
		return channel.SendFailure(rejectedUnlessNet(err), fmt.Errorf("SMTP end of body: %w", err))
	}
	return client.Quit()
}

// fromAddress 发件人；没填时使用 SMTP 账号
func (e *Notifier) fromAddress() string {
	if e.config.FromAddress != "" {
		return e.config.FromAddress
	}
	return e.config.SMTPUser
}

// buildMailMessage 构建邮件（只有纯文本一份）：主题按 RFC 2047 编码，正文按 base64 传输（UTF-8），正文的语言写在 Content-Language
func (e *Notifier) buildMailMessage(msg *channel.Message, sentAt time.Time) string {
	recipients := make([]string, len(e.config.ToAddresses))
	for i, recipient := range e.config.ToAddresses {
		recipients[i] = singleLine(recipient)
	}

	var sb strings.Builder
	sb.WriteString("From: " + singleLine(e.fromAddress()) + "\r\n")
	sb.WriteString("To: " + strings.Join(recipients, ", ") + "\r\n")
	sb.WriteString("Subject: " + mime.QEncoding.Encode("UTF-8", singleLine(msg.Subject)) + "\r\n")
	sb.WriteString("Date: " + sentAt.Format(time.RFC1123Z) + "\r\n")
	sb.WriteString("MIME-Version: 1.0\r\n")
	sb.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	sb.WriteString("Content-Transfer-Encoding: base64\r\n")
	if msg.Language != "" {
		sb.WriteString("Content-Language: " + singleLine(msg.Language) + "\r\n")
	}
	sb.WriteString("\r\n")

	normalized := strings.ReplaceAll(strings.ReplaceAll(msg.Body, "\r\n", "\n"), "\n", "\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(normalized))
	for len(encoded) > mailBodyLineLength {
		sb.WriteString(encoded[:mailBodyLineLength] + "\r\n")
		encoded = encoded[mailBodyLineLength:]
	}
	sb.WriteString(encoded + "\r\n")
	return sb.String()
}

// singleLine 去掉回车换行：头部的值里出现换行就能伪造出新的邮件头
func singleLine(value string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(value)
}

// rejectedUnlessNet SMTP 命令失败：网络层的错误（超时、断开）按网络归类，否则是对端拒收
func rejectedUnlessNet(err error) string {
	if kind := channel.ErrorKindOf(err); kind != channel.SendErrorOther {
		return kind
	}
	return channel.SendErrorRejected
}

// unreachableUnlessTimeout 握手阶段失败：超时按超时，否则算连不上
func unreachableUnlessTimeout(err error) string {
	if channel.ErrorKindOf(err) == channel.SendErrorTimeout {
		return channel.SendErrorTimeout
	}
	return channel.SendErrorUnreachable
}
