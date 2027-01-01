package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetProbeTargets(t *testing.T) {
	var path, cluster string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, cluster = r.URL.Path, r.Header.Get("X-Cluster-ID")
		_, _ = w.Write([]byte(`{"targets":[{"host":"shop.example.com","path":"/healthz","expect":"2xx","intervalSeconds":60,"failAfter":3}]}`))
	}))
	t.Cleanup(srv.Close)

	got, err := newTestGateway(srv.URL).GetProbeTargets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if path != "/agent/probe-targets" || cluster != "test-cluster" {
		t.Errorf("路径与集群头：%q %q", path, cluster)
	}
	if len(got) != 1 || got[0].Path != "/healthz" || got[0].IntervalSeconds != 60 {
		t.Errorf("配置：%+v", got)
	}

	rejected := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(rejected.Close)
	if _, err := newTestGateway(rejected.URL).GetProbeTargets(context.Background()); !errors.Is(err, ErrMasterRejectedIdentity) {
		t.Errorf("被拒绝时能认出是身份问题：%v", err)
	}
}
