package atlhyper_master_v2

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
)

// repoOptions 装仓库时另外交代的：现在开着哪几家外部登录；发件设置由部署配置给了的，用哪一份。写得不对时返回错误
func repoOptions(cfg *config.AppConfig) ([]repo.Option, error) {
	mailServer, err := deployedMailServer(cfg.SMTP)
	if err != nil {
		return nil, err
	}
	return []repo.Option{repo.WithOpenUpstreams(openUpstreams(cfg)...), repo.WithDeployedNotifySMTP(mailServer)}, nil
}

// mailServerVariables 发件设置的每一项（核对时报出来的字段名）写在哪个变量里
var mailServerVariables = map[string]string{
	"host": "MASTER_SMTP_HOST", "port": "MASTER_SMTP_PORT", "user": "MASTER_SMTP_USERNAME", "password": "MASTER_SMTP_PASSWORD", "fromAddress": "MASTER_SMTP_FROM",
}

// deployedMailServer 部署配置给的发件设置；没给时返回 nil。规则与网页上填的同一份，另外：一律要求加密，发件地址必填（缺没缺项在读配置时核对过）。
// ⛔ 错误里只写变量名，不写值
func deployedMailServer(c config.SMTPConfig) (*database.NotifySMTP, error) {
	if !c.Given() {
		return nil, nil
	}
	given := &model.UpdateNotifySMTPRequest{Host: c.Host, Port: int(c.Port), User: c.Username, Password: c.Password, TLS: true, FromAddress: c.From}
	err := model.ValidateNotifySMTP(given, true)
	var problem *model.InputProblem
	switch {
	case errors.As(err, &problem):
		return nil, fmt.Errorf("%s: %s", mailServerVariables[problem.Field], problem.Message)
	case err != nil:
		return nil, err
	case strings.ContainsFunc(c.Password, unicode.IsControl):
		return nil, fmt.Errorf("%s: 里面有换行之类的字符，多半是存进 Secret 时带上的", mailServerVariables["password"])
	}
	return &database.NotifySMTP{Host: given.Host, Port: given.Port, User: given.User, Password: given.Password, TLS: given.TLS, FromAddress: given.FromAddress}, nil
}
