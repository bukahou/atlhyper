package telemetry

import (
	"context"
	"testing"
	"time"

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

// 配了地址：链路、指标、日志都装上（gRPC 连接是用到时才建，不连也能装上）；关闭时不因采集器不在而卡住
func TestSetup_WithEndpoint(t *testing.T) {
	p, err := Setup(context.Background(), config.TelemetryConfig{OTLPEndpoint: "http://127.0.0.1:1", ServiceName: "atlhyper-controller"})
	if err != nil || !p.Enabled() || len(p.shutdowns) != 3 {
		t.Fatalf("链路、指标、日志三个导出：%v %v", p, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_ = p.Shutdown(ctx) // 采集器不在时导出失败是预期的，只要按时返回
}

func resourceAttrs(t *testing.T, cfg config.TelemetryConfig) map[string]string {
	t.Helper()
	res, err := newResource(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, kv := range res.Attributes() {
		got[string(kv.Key)] = kv.Value.Emit()
	}
	return got
}

// 没设标准变量：服务的命名空间仍是所在的命名空间（实体键只多出环境），环境按「atlhyper-<环境>」推出；
// 版本、实例（Pod 名）都报；就叫 atlhyper 的命名空间推不出环境、不报（不猜）
func TestNewResource_DerivedIdentity(t *testing.T) {
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "")
	withVersion(t, "dev-0000000")
	got := resourceAttrs(t, config.TelemetryConfig{ServiceName: "atlhyper-controller", PodNamespace: "atlhyper-dev", PodName: "atlhyper-controller-abc"})
	want := map[string]string{
		"service.name": "atlhyper-controller", "service.namespace": "atlhyper-dev", "deployment.environment.name": "dev",
		"service.instance.id": "atlhyper-controller-abc", "k8s.namespace.name": "atlhyper-dev", "k8s.pod.name": "atlhyper-controller-abc",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if got["service.version"] != "dev-0000000" || got["telemetry.sdk.name"] == "" {
		t.Errorf("版本与 SDK 属性都要报：%v", got)
	}
	got = resourceAttrs(t, config.TelemetryConfig{ServiceName: "atlhyper-controller", PodNamespace: "atlhyper", PodName: "p"})
	if _, ok := got["deployment.environment.name"]; ok || got["service.namespace"] != "atlhyper" {
		t.Errorf("推不出环境时不报环境、服务的命名空间照旧：%v", got)
	}
}

// 标准变量优先：OTEL_RESOURCE_ATTRIBUTES 给的服务的命名空间与环境、OTEL_SERVICE_NAME 给的服务名盖过推出来的；
// 推出来的 K8s 落点照旧
func TestNewResource_StandardEnvWins(t *testing.T) {
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "service.namespace=atlhyper,deployment.environment.name=prod,service.version=v9")
	t.Setenv("OTEL_SERVICE_NAME", "atlhyper-controller-x")
	got := resourceAttrs(t, config.TelemetryConfig{ServiceName: "atlhyper-controller", PodNamespace: "atlhyper-dev", PodName: "p-1"})
	if got["service.namespace"] != "atlhyper" || got["deployment.environment.name"] != "prod" || got["service.version"] != "v9" ||
		got["service.name"] != "atlhyper-controller-x" || got["k8s.namespace.name"] != "atlhyper-dev" || got["service.instance.id"] != "p-1" {
		t.Errorf("标准变量优先、K8s 落点照旧：%v", got)
	}
}

// 标准变量格式不对：启动失败（不静默用推出来的）
func TestNewResource_MalformedEnvFails(t *testing.T) {
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "service.namespace")
	if _, err := newResource(context.Background(), config.TelemetryConfig{ServiceName: "atlhyper-controller"}); err == nil {
		t.Error("格式不对要报错")
	}
}

func withVersion(t *testing.T, v string) {
	t.Helper()
	prev := buildVersion
	buildVersion = func() string { return v }
	t.Cleanup(func() { buildVersion = prev })
}
