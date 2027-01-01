package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/common/buildinfo"
	"AtlHyper/model_v3/agent"
)

// 心跳带上自己的版本：Master 的集群页与关于页靠它显示 Agent 版本
func TestHeartbeat_SendsVersion(t *testing.T) {
	var got agent.HeartbeatRequest
	var contentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	gw := newTestGateway(srv.URL)
	if err := gw.Heartbeat(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got.Version != buildinfo.Version() || got.Version == "" {
		t.Errorf("Version = %q, want %q", got.Version, buildinfo.Version())
	}
	if contentType != "application/json" {
		t.Errorf("Content-Type = %q", contentType)
	}
}
