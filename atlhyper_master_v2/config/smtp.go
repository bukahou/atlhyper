package config

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// SMTPConfig 发件服务器由部署配置给：五项都写，或一项都不写。
//
// 写了就以它为准：网页上的发件设置只能看、不能改，库里存过的那一份留着不用，去掉这几项又用回它。
// 没写 = 用网页上的。主机、发件地址这些写得对不对，开库之前另按网页那一套规则核对
type SMTPConfig struct {
	Host string `env:"MASTER_SMTP_HOST"`
	// Port 587 连上之后用 STARTTLS 加密，别的端口一连上就要是 TLS；对方不给加密就不寄
	Port     SMTPPort `env:"MASTER_SMTP_PORT"`
	Username string   `env:"MASTER_SMTP_USERNAME"` // 凭证：有的邮件服务拿访问密钥的编号当用户名
	Password string   `env:"MASTER_SMTP_PASSWORD"` // 凭证：无默认值
	// From 发件地址。必填：用户名不一定是邮箱，不能拿它顶替
	From string `env:"MASTER_SMTP_FROM"`
}

// Given 发件设置由部署配置给了没有
func (c SMTPConfig) Given() bool { return c.Host != "" }

func (c SMTPConfig) trimmed() SMTPConfig {
	c.Host, c.Username, c.From = strings.TrimSpace(c.Host), strings.TrimSpace(c.Username), strings.TrimSpace(c.From)
	return c
}

// smtpVariables 五项的变量名（SMTPConfig 的标签）
var smtpVariables = func() []string {
	var names []string
	for f := range reflect.TypeFor[SMTPConfig]().Fields() {
		names = append(names, f.Tag.Get("env"))
	}
	return names
}()

// checkSMTPComplete 只写了几项、或写着却是空的，启动失败：照常启动的话，以为配好了，要到有人收不到信才发现。
// environ 是全部环境变量；⛔ 报错里只有变量名，没有值
func checkSMTPComplete(environ map[string]string) error {
	var missing []string
	written := false
	for _, name := range smtpVariables {
		value, ok := environ[name]
		written = written || ok
		if strings.TrimSpace(value) == "" {
			missing = append(missing, name)
		}
	}
	if !written || len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("%s: 没有填。发件设置的 %d 项要么都填，要么把写着的都去掉（去掉就用网页上的发件设置）", strings.Join(missing, "、"), len(smtpVariables))
}

// SMTPPort 发件服务器的端口。⛔ 写错时报错里不带写了什么：和密码填串了的话，带出来的就是密码
type SMTPPort int

// UnmarshalText 实现 encoding.TextUnmarshaler（env 解析时调用；变量为空时不调用）
func (p *SMTPPort) UnmarshalText(text []byte) error {
	n, err := strconv.Atoi(strings.TrimSpace(string(text)))
	if err != nil || n < 1 || n > 65535 {
		return errors.New("要是 1 到 65535 之间的整数")
	}
	*p = SMTPPort(n)
	return nil
}
