package telemetry

import (
	"context"
	"testing"

	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"

	"AtlHyper/atlhyper_master_v2/config"
)

func TestSetup_NoEndpoint(t *testing.T) {
	p, err := Setup(context.Background(), config.TelemetryConfig{ServiceName: "atlhyper-controller"})
	if err != nil || p.Enabled() {
		t.Fatalf("没配地址时不导出：%v %v", p, err)
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Errorf("没装时关闭为空操作：%v", err)
	}
}

func TestNewResource(t *testing.T) {
	res, err := newResource(context.Background(), config.TelemetryConfig{ServiceName: "atlhyper-controller", PodNamespace: "atlhyper-dev", PodName: "atlhyper-controller-abc"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, kv := range res.Attributes() {
		got[string(kv.Key)] = kv.Value.Emit()
	}
	if got[string(semconv.ServiceNameKey)] != "atlhyper-controller" || got[string(semconv.ServiceNamespaceKey)] != "atlhyper-dev" ||
		got[string(semconv.K8SNamespaceNameKey)] != "atlhyper-dev" || got[string(semconv.K8SPodNameKey)] != "atlhyper-controller-abc" {
		t.Errorf("资源属性：%v", got)
	}
	res, _ = newResource(context.Background(), config.TelemetryConfig{ServiceName: "atlhyper-controller"})
	for _, kv := range res.Attributes() {
		if kv.Key == semconv.K8SNamespaceNameKey {
			t.Error("没有命名空间时不写")
		}
	}
}
