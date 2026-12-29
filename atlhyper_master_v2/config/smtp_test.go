package config

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"AtlHyper/model_v3/owncred"
)

// mailServer 五项都写全的发件设置（占位值）
var mailServer = map[string]string{
	"MASTER_SMTP_HOST":     "smtp.example.com",
	"MASTER_SMTP_PORT":     "587",
	"MASTER_SMTP_USERNAME": "placeholder-smtp-user",
	"MASTER_SMTP_PASSWORD": "placeholder-smtp-password",
	"MASTER_SMTP_FROM":     "noreply@example.com",
}

// 一项都没写：没由部署配置给，照旧用网页上的
func TestLoad_MailServerNotGiven(t *testing.T) {
	c, err := loadWith(t, nil, nil)
	if err != nil || c.SMTP.Given() || c.SMTP != (SMTPConfig{}) {
		t.Errorf("%+v %v", c.SMTP, err)
	}
}

// 五项都写了：照写的来；主机、用户名、发件地址两头的空白去掉（存进 Secret 时多半会带上换行）
func TestLoad_MailServerGiven(t *testing.T) {
	c, err := loadWith(t, mailServer, map[string]string{"MASTER_SMTP_HOST": " smtp.example.com\n", "MASTER_SMTP_USERNAME": "placeholder-smtp-user\n", "MASTER_SMTP_FROM": "noreply@example.com "})
	want := SMTPConfig{Host: "smtp.example.com", Port: 587, Username: "placeholder-smtp-user", Password: "placeholder-smtp-password", From: "noreply@example.com"}
	if err != nil || !c.SMTP.Given() || c.SMTP != want {
		t.Errorf("读出来的不对（%v）", err)
	}
}

// 只写了几项、或写着却是空的：起不来，写明缺哪几项；写了的不提，任何一项的值都不写出来
func TestLoad_MailServerIncomplete(t *testing.T) {
	names := slices.Sorted(maps.Keys(mailServer))
	cases := map[string]map[string]string{"都写着、都是空的": {}, "只写了密码": {"MASTER_SMTP_PASSWORD": mailServer["MASTER_SMTP_PASSWORD"]}, "只写了主机与端口": {"MASTER_SMTP_HOST": "smtp.example.com", "MASTER_SMTP_PORT": "587"}}
	for _, name := range names {
		without, blank := maps.Clone(mailServer), maps.Clone(mailServer)
		delete(without, name)
		blank[name] = " "
		cases["没写 "+name], cases[name+" 只有空白"] = without, blank
	}
	for label, given := range cases {
		written := maps.Clone(given)
		if label == "都写着、都是空的" {
			for _, name := range names {
				written[name] = ""
			}
		}
		_, err := loadWith(t, written, nil)
		if err == nil {
			t.Errorf("%s：应启动失败", label)
			continue
		}
		missing, _, _ := strings.Cut(err.Error(), ": ")
		for _, name := range names {
			if want := strings.TrimSpace(given[name]) == ""; strings.Contains(missing, name) != want {
				t.Errorf("%s：缺的几项里有没有 %s = %v：%v", label, name, !want, err)
			}
		}
		for _, value := range mailServer {
			if strings.Contains(err.Error(), value) {
				t.Errorf("%s：把值写进了报错：%v", label, err)
			}
		}
	}
}

// 端口不对：起不来，写明是哪一项；不写出填了什么 —— 和密码填串了的话，写出来的就是密码
func TestLoad_MailServerPort(t *testing.T) {
	for _, bad := range []string{"placeholder-smtp-password", "0", "-1", "65536", "587/tcp", "5 87"} {
		_, err := loadWith(t, mailServer, map[string]string{"MASTER_SMTP_PORT": bad})
		if err == nil || !strings.Contains(err.Error(), "MASTER_SMTP_PORT") || len(bad) > 2 && strings.Contains(err.Error(), bad) {
			t.Errorf("%q：%v", bad, err)
		}
	}
}

// 备份、还原、发设定码的子命令不看这几项：写错了也照常能跑
func TestSubcommandsIgnoreMailServer(t *testing.T) {
	if _, err := loadWith(t, map[string]string{"MASTER_SMTP_HOST": "smtp.example.com", "MASTER_SMTP_PORT": "not-a-port"}, nil); err == nil {
		t.Fatal("主控这样应起不来，这条测试才有意义")
	}
	if _, err := LoadDatabase(); err != nil {
		t.Errorf("备份与还原：%v", err)
	}
	if _, err := LoadAccountRecovery(); err != nil {
		t.Errorf("发设定码：%v", err)
	}
}

// 用户名与密码都是自己的凭据（页面与 AI 那边据此隐去）；服务器、端口、发件地址不是
func TestMailServerCredentialsAreOwn(t *testing.T) {
	for name := range mailServer {
		if want := name == "MASTER_SMTP_USERNAME" || name == "MASTER_SMTP_PASSWORD"; owncred.IsVariable(name) != want {
			t.Errorf("%s 算不算凭据：%v", name, !want)
		}
	}
}
