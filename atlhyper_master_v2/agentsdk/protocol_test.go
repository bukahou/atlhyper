package agentsdk

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/common/logger"
	"AtlHyper/model_v3/agentproto"
)

// 接受 [下限, 主控版本]：等于下限、在中间、等于上限照收；低于下限、高于主控、不带或读不懂都拒，各有各的码
func TestCheckAgentProtocol(t *testing.T) {
	const minVersion, masterVersion = 2, 4
	for _, c := range []struct {
		header      string
		wantVersion int
		wantCode    string // 空 = 接受
	}{
		{"2", 2, ""},
		{"3", 3, ""},
		{"4", 4, ""},
		{"1", 1, agentproto.CodeTooOld},
		{"5", 5, agentproto.CodeTooNew},
		{"", 0, agentproto.CodeMissing},
		{"abc", 0, agentproto.CodeMissing},
		{"0", 0, agentproto.CodeMissing},
		{"-3", 0, agentproto.CodeMissing},
		{"03", 0, agentproto.CodeMissing},
		{" 3", 0, agentproto.CodeMissing},
	} {
		version, rejection := checkAgentProtocol(c.header, minVersion, masterVersion)
		gotCode := ""
		if rejection != nil {
			gotCode = rejection.Code
			if rejection.AgentVersion != c.wantVersion || rejection.MinVersion != minVersion || rejection.MasterVersion != masterVersion {
				t.Errorf("%q: rejection = %+v", c.header, rejection)
			}
		}
		if version != c.wantVersion || gotCode != c.wantCode {
			t.Errorf("%q: version=%d code=%q, want %d %q", c.header, version, gotCode, c.wantVersion, c.wantCode)
		}
	}
}

// 这一批的下限：现在的代理（带当前版本头）照收；下限就是 MinAgentProtocol
func TestMinAgentProtocol_AcceptsCurrentAgents(t *testing.T) {
	if MinAgentProtocol > agentproto.Version {
		t.Fatalf("下限 %d 高于主控自己的版本 %d", MinAgentProtocol, agentproto.Version)
	}
	if _, rejection := checkAgentProtocol(agentproto.HeaderValue(), MinAgentProtocol, agentproto.Version); rejection != nil {
		t.Fatalf("当前版本的代理被拒：%+v", rejection)
	}
	s := NewServer(Config{})
	if s.minProtocolOrDefault() != MinAgentProtocol {
		t.Errorf("默认下限 = %d, want %d", s.minProtocolOrDefault(), MinAgentProtocol)
	}
}

func captureAgentSDKLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	logger.Init(logger.Config{Level: "debug", Format: "json", Output: &buf})
	t.Cleanup(func() { logger.Init(logger.Config{}) })
	return &buf
}

func protocolWarnLines(buf *bytes.Buffer) []string {
	var out []string
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, `"level":"WARN"`) && strings.Contains(line, "代理协议版本不在接受范围内") {
			out = append(out, line)
		}
	}
	return out
}

func (f *authFixture) doWithProtocol(target, protocol string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	if protocol != "" {
		req.Header.Set(agentproto.Header, protocol)
	}
	req.Header.Set("Authorization", "Bearer "+f.tokenC1)
	rec := httptest.NewRecorder()
	f.server.routes().ServeHTTP(rec, req)
	return rec
}

// 低于下限的代理：心跳与快照都 426 + 错误码，不进处理；记一条 WARN（谁、什么版本、下限多少），同一集群同一原因一分钟只记一条；
// 管理页能取到被拒的码与版本。之后升级了的代理（版本够了）照收，被拒清掉
func TestRequireProtocol_RejectsBelowMinimum(t *testing.T) {
	buf := captureAgentSDKLogs(t)
	f := newAuthFixture(t, AuthModeEnforce)
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	f.server.protocolStatus = NewProtocolStatusTracker(func() time.Time { return clock })
	f.server.minProtocol = agentproto.Version + 1 // 让当前版本的代理低于下限

	for _, path := range []string{"/agent/heartbeat", "/agent/snapshot"} {
		rec := f.doWithProtocol(path, agentproto.HeaderValue(), []byte(`{}`))
		if rec.Code != http.StatusUpgradeRequired {
			t.Fatalf("%s: status = %d, want 426", path, rec.Code)
		}
		var body agentproto.Rejection
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: 拒绝的响应体不是 JSON：%v %s", path, err, rec.Body)
		}
		if body.Code != agentproto.CodeTooOld || body.AgentVersion != agentproto.Version || body.MinVersion != agentproto.Version+1 || body.MasterVersion != agentproto.Version {
			t.Errorf("%s: body = %+v", path, body)
		}
	}
	if len(f.processor.heartbeats) != 0 || len(f.processor.snapshots) != 0 {
		t.Errorf("被拒的请求进了处理：heartbeats=%v snapshots=%v", f.processor.heartbeats, f.processor.snapshots)
	}
	warns := protocolWarnLines(buf)
	if len(warns) != 1 {
		t.Fatalf("WARN %d 条, want 1（同一集群同一原因限频）：%v", len(warns), warns)
	}
	for _, want := range []string{`"cluster":"c1"`, `"code":"agent_protocol_too_old"`, `"agentVersion":1`, `"minVersion":2`} {
		if !strings.Contains(warns[0], want) {
			t.Errorf("WARN 缺 %s：%s", want, warns[0])
		}
	}
	version, rejected, at := f.server.protocolStatus.AgentProtocol("c1")
	if version != 0 || rejected == nil || rejected.Code != agentproto.CodeTooOld || !at.Equal(clock) {
		t.Errorf("记下的 = %d %+v %v", version, rejected, at)
	}

	// 对照：下限回到当前版本（等于下限）照收，被拒清掉，版本记下
	f.server.minProtocol = agentproto.Version
	if rec := f.doWithProtocol("/agent/heartbeat", agentproto.HeaderValue(), []byte(`{}`)); rec.Code != http.StatusOK {
		t.Fatalf("等于下限：status = %d", rec.Code)
	}
	if version, rejected, _ := f.server.protocolStatus.AgentProtocol("c1"); version != agentproto.Version || rejected != nil {
		t.Errorf("接受后 = %d %+v, want %d nil", version, rejected, agentproto.Version)
	}
	if len(f.processor.heartbeats) != 1 {
		t.Errorf("heartbeats = %v", f.processor.heartbeats)
	}
}

// 不带版本头的代理照旧拒收（码 missing），⛔ 不当成版本 0 放行；高于主控的拒收（码 too_new）
func TestRequireProtocol_MissingAndTooNew(t *testing.T) {
	f := newAuthFixture(t, AuthModeEnforce)
	for protocol, want := range map[string]string{"": agentproto.CodeMissing, "99": agentproto.CodeTooNew} {
		rec := f.doWithProtocol("/agent/snapshot", protocol, []byte(`{}`))
		var body agentproto.Rejection
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != http.StatusUpgradeRequired || body.Code != want {
			t.Errorf("%q: status=%d code=%q, want 426 %q", protocol, rec.Code, body.Code, want)
		}
	}
	if len(f.processor.snapshots) != 0 {
		t.Errorf("snapshots = %v", f.processor.snapshots)
	}
}

// 认证在前：强制模式下没通过认证的请求是 401，不会把别的集群记成「协议被拒」；对照：带了有效令牌的被拒记在令牌的集群名下
func TestRequireProtocol_AfterAuthentication(t *testing.T) {
	f := newAuthFixture(t, AuthModeEnforce)
	f.server.protocolStatus = NewProtocolStatusTracker(nil)
	req := httptest.NewRequest(http.MethodPost, "/agent/heartbeat", nil)
	req.Header.Set("X-Cluster-ID", "c1")
	rec := httptest.NewRecorder()
	f.server.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("没带令牌也没带版本：status = %d, want 401", rec.Code)
	}
	if _, rejected, _ := f.server.protocolStatus.AgentProtocol("c1"); rejected != nil {
		t.Errorf("没通过认证的请求被记成了协议被拒：%+v", rejected)
	}
	if rec := f.doWithProtocol("/agent/heartbeat", "", nil); rec.Code != http.StatusUpgradeRequired {
		t.Fatalf("带令牌、不带版本：status = %d, want 426", rec.Code)
	}
	if _, rejected, _ := f.server.protocolStatus.AgentProtocol("c1"); rejected == nil || rejected.Code != agentproto.CodeMissing {
		t.Errorf("令牌的集群没记上被拒：%+v", rejected)
	}
}

// 版本第一次见到或变了才报 INFO；被拒之后又被接受也算变化（清掉被拒）
func TestProtocolStatusTracker_RecordAccepted(t *testing.T) {
	tr := NewProtocolStatusTracker(nil)
	steps := []struct {
		version int
		want    bool
	}{{1, true}, {1, false}, {2, true}, {2, false}}
	for i, step := range steps {
		if got := tr.recordAccepted("c1", step.version); got != step.want {
			t.Errorf("第 %d 步 recordAccepted(%d) = %v, want %v", i, step.version, got, step.want)
		}
	}
	tr.recordRejection("c1", agentproto.Rejection{Code: agentproto.CodeTooOld, AgentVersion: 2, MinVersion: 3})
	if version, rejected, _ := tr.AgentProtocol("c1"); version != 2 || rejected == nil {
		t.Errorf("被拒后应留着原来的版本：%d %+v", version, rejected)
	}
	tr.recordAccepted("c1", 3)
	if version, rejected, _ := tr.AgentProtocol("c1"); version != 3 || rejected != nil {
		t.Errorf("又被接受后 = %d %+v", version, rejected)
	}
	if version, rejected, _ := tr.AgentProtocol("never"); version != 0 || rejected != nil {
		t.Errorf("没来过的集群 = %d %+v", version, rejected)
	}
	var nilTracker *ProtocolStatusTracker
	nilTracker.recordAccepted("c1", 1)
	nilTracker.recordRejection("c1", agentproto.Rejection{})
	if version, rejected, _ := nilTracker.AgentProtocol("c1"); version != 0 || rejected != nil {
		t.Error("nil 记录器应当什么都不知道")
	}
}
