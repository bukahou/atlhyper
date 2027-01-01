package agentsdk

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"AtlHyper/model_v3/probe"
)

type fakeProbeTargets struct{ asked string }

func (f *fakeProbeTargets) Targets(_ context.Context, clusterID string) ([]probe.Target, error) {
	f.asked = clusterID
	return []probe.Target{{Host: "shop.example.com", Path: "/healthz", Expect: probe.Expect2xx, IntervalSeconds: 60, FailAfter: 3}}, nil
}

// 按令牌的集群给配置；没有令牌时（enforce）拒绝；没接上配置时给空列表
func TestProbeTargets(t *testing.T) {
	f := newAuthFixture(t, AuthModeEnforce)
	src := &fakeProbeTargets{}
	f.server.probeTargets = src

	rec := f.do(http.MethodGet, "/agent/probe-targets", f.tokenC1, "", nil)
	if rec.Code != http.StatusOK || src.asked != "c1" {
		t.Fatalf("按令牌的集群：%d %q %s", rec.Code, src.asked, rec.Body)
	}
	var body probe.TargetsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Targets) != 1 || body.Targets[0].Path != "/healthz" {
		t.Errorf("响应：%s %v", rec.Body, err)
	}
	if rec := f.do(http.MethodGet, "/agent/probe-targets", "", "c1", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("没带令牌：%d", rec.Code)
	}
	if rec := f.do(http.MethodPost, "/agent/probe-targets", f.tokenC1, "", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("只认 GET：%d", rec.Code)
	}

	f.server.probeTargets = nil
	rec = f.do(http.MethodGet, "/agent/probe-targets", f.tokenC1, "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"targets\":[]}\n" {
		t.Errorf("没接上时给空列表：%d %q", rec.Code, rec.Body)
	}
}
