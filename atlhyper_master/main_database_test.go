package atlhyper_master

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/common/logger/loggertest"
)

// 主控在这一种主库上真的起来：能登录，写一条读得回，停掉再起还在；日志里没有连接地址与密码
func TestMaster_RunsOnMainDatabase(t *testing.T) {
	where := databasetest.Empty(t) // 先要库：下面把环境变量都清掉
	_, output := loggertest.CaptureExport(t)
	cleanConfig(t, filepath.Join(t.TempDir(), "master.db"), freePort(t))
	settings := &config.GlobalConfig.Database
	settings.Type, settings.DSN = where.Type, where.DSN
	if where.Path != "" {
		settings.Path = where.Path
	}
	config.GlobalConfig.Server.AgentSDKPort = freePort(t)

	client := runMaster(t)
	client.signIn()
	status, _, raw := client.do(http.MethodPost, "/api/v2/maintenance-windows", strings.NewReader(
		`{"name":"每周升级","clusterId":"c1","namespace":"shop","subject":"","kind":"weekly","weekdays":[6],"startTime":"02:00","durationMinutes":60,"timeZone":"UTC","enabled":true}`))
	if status != http.StatusCreated {
		t.Fatalf("写一条：%d %s", status, raw)
	}
	again := runMaster(t) // 前一个先停掉
	again.signIn()
	if status, _, raw = again.do(http.MethodGet, "/api/v2/maintenance-windows", nil); status != http.StatusOK || !strings.Contains(string(raw), "每周升级") {
		t.Errorf("重启之后读不回：%d %s", status, raw)
	}
	stopMaster(t)

	// 对照：库名（文件的那种是路径）是启动时一定写出来的，找得到才说明下面不是在空的里面找
	written := output.String()
	engine, err := database.EngineFor(where.Type)
	if err != nil {
		t.Fatal(err)
	}
	if name := engine.DatabaseName(database.Config{Path: settings.Path, DSN: settings.DSN}); !strings.Contains(written, name) || !strings.Contains(written, "Master 启动成功") {
		t.Fatalf("日志里没有库名，下面的核对不算数：%d 个字节", len(written))
	}
	if where.DSN == "" {
		return
	}
	account, _, _ := strings.Cut(settings.DSN, "@")
	_, password, _ := strings.Cut(account, ":")
	for what, secret := range map[string]string{"连接地址": settings.DSN, "密码": password} {
		if secret == "" || strings.Contains(written, secret) {
			t.Errorf("日志里有%s（或没有读出来）", what)
		}
	}
}

// running 正在跑的那一个怎么停
var running func()

func stopMaster(t *testing.T) {
	t.Helper()
	if running != nil {
		running()
		running = nil
	}
}

// runMaster 照程序入口那样把主控跑起来，等到接口答得上；前一个还在跑就先停掉
func runMaster(t *testing.T) *readClient {
	t.Helper()
	stopMaster(t)
	m, err := NewMaster()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	signal.Notify(make(chan os.Signal, 1), syscall.SIGTERM) // 这个测试进程自己不因它退出
	ended := make(chan error, 1)
	go func() { ended <- m.Run(ctx) }()
	running = func() { // 主控等的是退出信号；接口答得上时它可能还没开始等，所以隔一会儿再送一次
		defer cancel()
		for {
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			select {
			case err := <-ended:
				if err != nil {
					t.Errorf("停掉主控：%v", err)
				}
				return
			case <-time.After(time.Second):
			}
		}
	}
	t.Cleanup(func() { stopMaster(t) })
	base := fmt.Sprintf("http://127.0.0.1:%d", config.GlobalConfig.Server.GatewayPort)
	client := &readClient{t: t, base: base, http: &http.Client{Timeout: 30 * time.Second}}
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(100 * time.Millisecond) {
		resp, err := client.http.Get(base + "/api/v2/auth/me")
		if err == nil {
			defer resp.Body.Close()
			if json.NewDecoder(resp.Body).Decode(&map[string]any{}) == nil {
				return client
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("一分钟还答不上：%v", err)
		}
	}
}
