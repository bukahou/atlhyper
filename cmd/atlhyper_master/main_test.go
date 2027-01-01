package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// asProgramEnv 带上它重跑这个测试程序时，就是在跑主控程序本身
const asProgramEnv = "ATLHYPER_TEST_AS_PROGRAM"

func TestMain(m *testing.M) {
	if os.Getenv(asProgramEnv) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// 带子命令时只执行子命令：不启动主控，也不要求主控启动时必填的配置；不带参数时照旧去启动主控
func TestMain_SubcommandDoesNotStartMaster(t *testing.T) {
	run := func(args ...string) (string, error) {
		cmd := exec.Command(os.Args[0], args...)
		cmd.Env = []string{asProgramEnv + "=1"} // 什么配置都没有
		cmd.Dir = t.TempDir()
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run("backup", "--help"); err != nil || !strings.Contains(out, "restore [--json]") {
		t.Errorf("--help：%v\n%s", err, out)
	}
	if out, err := run("backup", "b1"); err == nil || !strings.Contains(out, "没有主控的库") {
		t.Errorf("没有库时：%v\n%s", err, out)
	}
	if out, err := run(); err == nil || !strings.Contains(out, "配置无效") {
		t.Errorf("不带参数应去启动主控（这里没有配置，启动失败）：%v\n%s", err, out)
	}
}
