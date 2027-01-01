package wiring

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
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
