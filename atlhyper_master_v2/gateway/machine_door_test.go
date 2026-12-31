package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_master_v2/machines"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/machine"
)

const machineToken = "atlm_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// fakeIntake 只认一枚令牌；结果由测试给，记下收到的
type fakeIntake struct {
	result machines.UploadResult
	got    []machines.Upload
	body   string
	report string
}

func (f *fakeIntake) Identify(token string) (machines.Machine, bool) {
	if token != machineToken {
		return machines.Machine{}, false
	}
	return machines.Machine{ID: "m1", ClusterID: "c1", Name: "backup-01", LastSeenAt: time.Unix(1700000000, 0), MetricsAt: time.Unix(1700000005, 0)}, true
}

func (f *fakeIntake) Receive(_ context.Context, _ machines.Machine, up machines.Upload) machines.UploadResult {
	body, _ := io.ReadAll(up.Body)
	f.got, f.body = append(f.got, up), string(body)
	return f.result
}

func (f *fakeIntake) StationReady(cluster string) bool { return cluster == "c1" }

func (f *fakeIntake) CollectorConfig(m machines.Machine, part machineconfig.OfficialPart) ([]byte, error) {
	return fmt.Appendf(nil, "receivers: {} # %s %+v", m.Name, part), nil
}

func (f *fakeIntake) CollectPlan(machines.Machine) string { return "revision=ab\nlogs=off\n" }

func (f *fakeIntake) NoteInstalled(_ context.Context, m machines.Machine, report string) error {
	if f.report = m.Name + " " + report; report == "bad" {
		return errors.New("读不懂")
	}
	return nil
}

func machineRequest(method, path, token, body string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("Content-Type", "application/x-protobuf")
	r.Header.Set("Content-Encoding", "gzip")
	return r
}

func answer(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// 除了脚本，没有这台机器的令牌什么都做不了；有令牌也只有这几处
func TestMachineDoor_Token(t *testing.T) {
	intake := &fakeIntake{}
	h := newMachineDoor(MachineDoorConfig{Machines: intake})
	for _, c := range []struct{ method, path string }{{"POST", "/ingest/v1/metrics"}, {"POST", "/ingest/v1/logs"}, {"GET", "/ingest/v1/config"}, {"GET", "/ingest/v1/plan"}, {"GET", "/ingest/v1/status"}, {"POST", "/ingest/v1/installed"}} {
		for name, token := range map[string]string{"没带": "", "不对的": machineToken + "x", "集群的": "atlk_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"} {
			if rec := answer(h, machineRequest(c.method, c.path, token, "x")); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %s，令牌%s：%d", c.method, c.path, name, rec.Code)
			}
		}
		if rec := answer(h, machineRequest(c.method, c.path, machineToken, "x")); rec.Code >= http.StatusMultipleChoices || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s：%d %v", c.method, c.path, rec.Code, rec.Header())
		}
	}
	if len(intake.got) != 2 {
		t.Errorf("令牌不对的也读了请求体：收了 %d 批", len(intake.got))
	}
	// 读不到别的：没有这个地址、不是这个方法
	for _, c := range []struct {
		method, path string
		want         int
	}{{"GET", "/ingest/v1/metrics", 405}, {"POST", "/ingest/v1/traces", 404}, {"GET", "/ingest/v1/machines", 404}, {"GET", "/ingest", 404}, {"GET", "/machines", 404}, {"POST", "/machines/install.sh", 405}} {
		if rec := answer(h, machineRequest(c.method, c.path, machineToken, "")); rec.Code != c.want {
			t.Errorf("%s %s：%d，要 %d", c.method, c.path, rec.Code, c.want)
		}
	}
}

// 一批怎样了，照实回；收不了的说多久再来
func TestMachineDoor_Upload(t *testing.T) {
	intake := &fakeIntake{}
	h := newMachineDoor(MachineDoorConfig{Machines: intake})
	for result, want := range map[machines.UploadResult]struct {
		code  int
		retry string
	}{
		machines.UploadStored: {200, ""}, machines.UploadRefused: {400, ""}, machines.UploadTooLarge: {413, ""}, machines.UploadUnsupported: {415, ""},
		machines.UploadNoStation: {503, "20"}, machines.UploadLater: {503, "5"},
	} {
		intake.result = result
		rec := answer(h, machineRequest("POST", "/ingest/v1/metrics", machineToken, "body"))
		if rec.Code != want.code || rec.Header().Get("Retry-After") != want.retry {
			t.Errorf("%v：%d，隔 %q 秒，要 %+v", result, rec.Code, rec.Header().Get("Retry-After"), want)
		}
		if result == machines.UploadStored && (rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "application/x-protobuf") {
			t.Errorf("收下了要回空的、同一种写法：%q %v", rec.Body, rec.Header())
		}
	}
	up := intake.got[0]
	if up.Signal != "metrics" || up.ContentType != "application/x-protobuf" || up.ContentEncoding != "gzip" || up.Size != 4 || intake.body != "body" {
		t.Errorf("交过去的：%+v %q", up, intake.body)
	}
	for path, want := range map[string]string{"/ingest/v1/logs": "logs", "/ingest/apps/v1/traces": "app_traces", "/ingest/apps/v1/metrics": "app_metrics", "/ingest/apps/v1/logs": "app_logs"} {
		answer(h, machineRequest("POST", path, machineToken, "body"))
		if got := intake.got[len(intake.got)-1].Signal; got != want {
			t.Errorf("%s 当成了 %s", path, got)
		}
	}
}

// atOneMoment 时钟停着跑：限次按整分算，送满上限的途中跨过一个整分，前面的就不全算数了
func atOneMoment(t *testing.T, test func(t *testing.T)) {
	t.Helper()
	synctest.Test(t, test)
}

// 一台送得太密只挡它自己，回的是采集器会重送的状态码；别的来源、别的机器不受影响
func TestMachineDoor_Limits(t *testing.T) {
	atOneMoment(t, func(t *testing.T) {
		h := newMachineDoor(MachineDoorConfig{Machines: &fakeIntake{}, ClientIPHeader: "CF-Connecting-IP"})
		send := func(ip, token string) *httptest.ResponseRecorder {
			r := machineRequest("POST", "/ingest/v1/metrics", token, "x")
			r.Header.Set("CF-Connecting-IP", ip)
			return answer(h, r)
		}
		for range ingestPerMachine {
			if rec := send("192.0.2.1", machineToken); rec.Code != http.StatusOK {
				t.Fatalf("还没到上限：%d", rec.Code)
			}
		}
		for _, path := range []string{"/ingest/v1/logs", "/ingest/apps/v1/traces", "/ingest/apps/v1/metrics"} {
			if rec := answer(h, machineRequest("POST", path, machineToken, "x")); rec.Code != http.StatusOK {
				t.Errorf("每一种各算各的，%s：%d", path, rec.Code)
			}
		}
		if rec := send("192.0.2.2", machineToken); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
			t.Errorf("一台送得太密，换个地址也一样：%d %v", rec.Code, rec.Header())
		}
		for range ingestPerSource {
			send("192.0.2.3", "atlm_wrong")
		}
		if rec := send("192.0.2.3", "atlm_wrong"); rec.Code != http.StatusTooManyRequests {
			t.Errorf("一个地址乱来：%d", rec.Code)
		}
		if rec := send("192.0.2.4", "atlm_wrong"); rec.Code != http.StatusUnauthorized {
			t.Errorf("别的地址：%d", rec.Code)
		}
	})
}

func TestMachineDoor_ScriptAndSettings(t *testing.T) {
	intake := &fakeIntake{}
	h := newMachineDoor(MachineDoorConfig{Machines: intake})
	script := answer(h, httptest.NewRequest("GET", installScriptPath, nil))
	if script.Code != http.StatusOK || !strings.HasPrefix(script.Body.String(), "#!/bin/sh\n") || !strings.HasPrefix(script.Header().Get("Content-Type"), "text/x-shellscript") {
		t.Errorf("脚本：%d %v", script.Code, script.Header())
	}
	for query, want := range map[string]machineconfig.OfficialPart{"": {}, "?part=docker": {Docker: true}, "?part=apps": {Apps: true}, "?part=apps-docker": {Apps: true, Bridge: true}, "?without=journal": {NoJournal: true}} {
		if got := answer(h, machineRequest("GET", "/ingest/v1/config"+query, machineToken, "")).Body.String(); got != fmt.Sprintf("receivers: {} # backup-01 %+v", want) {
			t.Errorf("配置 %s：%q", query, got)
		}
	}
	if got := answer(h, machineRequest("GET", "/ingest/v1/plan", machineToken, "")).Body.String(); got != "revision=ab\nlogs=off\n" {
		t.Errorf("收什么：%q", got)
	}
	for body, want := range map[string]int{"revision=ab\n": 204, "bad": 400, strings.Repeat("x", maxInstalled+1): 400} {
		if rec := answer(h, machineRequest("POST", "/ingest/v1/installed", machineToken, body)); rec.Code != want {
			t.Errorf("送回来 %.20q：%d，要 %d", body, rec.Code, want)
		}
	}
	if intake.report != "backup-01 bad" && intake.report != "backup-01 revision=ab\n" {
		t.Errorf("太大的也交过去了：%.40q", intake.report)
	}
	if got := answer(h, machineRequest("GET", "/ingest/v1/status", machineToken, "")).Body.String(); got != "machine=backup-01\nstation=true\nreceived=1700000000\nmetrics=1700000005\n" {
		t.Errorf("状态：%q", got)
	}
}

// 令牌不进日志、不进回答
func TestMachineDoor_TokenStaysOut(t *testing.T) {
	var logs bytes.Buffer
	logger.Init(logger.Config{Level: "debug", Output: &logs})
	t.Cleanup(func() { logger.Init(logger.Config{}) })
	h := newMachineDoor(MachineDoorConfig{Machines: &fakeIntake{result: machines.UploadLater}})
	const wrong = "atlm_BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	for _, token := range []string{machineToken, wrong} {
		for _, r := range []*http.Request{machineRequest("POST", "/ingest/v1/metrics", token, "x"), machineRequest("GET", "/ingest/v1/status", token, ""), machineRequest("GET", "/ingest/v1/config", token, "")} {
			rec := answer(h, r)
			if strings.Contains(rec.Body.String()+logs.String(), token) {
				t.Errorf("%s 带出了令牌", r.URL.Path)
			}
		}
	}
	if !strings.Contains(logs.String(), "backup-01") {
		t.Error("一条日志都没有接到，上面等于没查")
	}
}

// 安装脚本的说明：不用登录；这个主控的脚本没有签名时说没有
func TestMachineDoor_ScriptRelease(t *testing.T) {
	var signed []byte
	h := newMachineDoor(MachineDoorConfig{Machines: &fakeIntake{}, ScriptRelease: func() []byte { return signed }})
	ask := func() *httptest.ResponseRecorder {
		return answer(h, httptest.NewRequest(http.MethodGet, "/machines/install.sh.release", nil))
	}
	if rec := ask(); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "not signed") {
		t.Errorf("没有签名：%d %q", rec.Code, rec.Body)
	}
	signed = []byte("version=x\nsignature=y\n")
	if rec := ask(); rec.Code != http.StatusOK || rec.Body.String() != string(signed) || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("签过的：%d %v %q", rec.Code, rec.Header(), rec.Body)
	}
}

// 机器用的程序：不用登录，能接着上次断的地方下载；没有带的说没有，⛔ 不给一页网页
func TestMachineDoor_Program(t *testing.T) {
	dir := t.TempDir()
	h := newMachineDoor(MachineDoorConfig{Machines: &fakeIntake{}, ProgramPath: func(p machine.Platform) string { return filepath.Join(dir, p.String()) }, ReleasePath: func(p machine.Platform) string { return filepath.Join(dir, p.String()+".release") }})
	if err := os.WriteFile(filepath.Join(dir, "linux-amd64.release"), []byte("version=x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := answer(h, httptest.NewRequest(http.MethodGet, "/machines/atlhyper-agent-linux-amd64.release", nil)); rec.Code != http.StatusOK || rec.Body.String() != "version=x\n" {
		t.Errorf("发布说明：%d %q", rec.Code, rec.Body)
	}
	if rec := answer(h, httptest.NewRequest(http.MethodGet, "/machines/atlhyper-agent-linux-arm64.release", nil)); rec.Code != http.StatusNotFound {
		t.Errorf("没有带的说明：%d", rec.Code)
	}
	if err := os.WriteFile(filepath.Join(dir, "linux-arm64"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := "/machines/" + machine.PlatformOf("", "arm64").ProgramFile()
	if !isMachinePath(path) {
		t.Errorf("%s 归了网页", path)
	}
	if rec := answer(h, httptest.NewRequest(http.MethodGet, path, nil)); rec.Code != http.StatusOK || rec.Body.String() != "0123456789" || rec.Header().Get("Content-Type") != "application/gzip" {
		t.Errorf("%d %v %q", rec.Code, rec.Header(), rec.Body)
	}
	rest := httptest.NewRequest(http.MethodGet, path, nil)
	rest.Header.Set("Range", "bytes=6-")
	if rec := answer(h, rest); rec.Code != http.StatusPartialContent || rec.Body.String() != "6789" {
		t.Errorf("接着下载：%d %q", rec.Code, rec.Body)
	}
	for _, none := range []machine.Platform{{OS: "linux", Arch: "amd64"}, {OS: machine.SystemMac, Arch: "arm64"}, {OS: machine.SystemMac, Arch: "amd64"}} {
		if rec := answer(h, httptest.NewRequest(http.MethodGet, "/machines/"+none.ProgramFile(), nil)); rec.Code != http.StatusNotFound {
			t.Errorf("没有带的 %s：%d", none, rec.Code)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "darwin-arm64"), []byte("mac"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := answer(h, httptest.NewRequest(http.MethodGet, "/machines/atlhyper-agent-darwin-arm64.gz", nil)); rec.Code != http.StatusOK || rec.Body.String() != "mac" {
		t.Errorf("Mac 用的：%d %q", rec.Code, rec.Body)
	}
}
