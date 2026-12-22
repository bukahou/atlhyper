package apm

import "testing"

// 环境的新旧名：只有新名 / 只有旧名 / 新旧都有认新名 / 新名为空认旧名 / 都没有为空串（不从命名空间推）。
// 实例（Pod 名优先于 service.instance.id）与工作负载的先后规则只在 Agent 的查询里（instanceExpr、workloadRefExpr），由那边的测试守
func TestResourceAttrs_EnvironmentNewAndLegacyNames(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]string
		env   string
	}{
		{"只有新名", map[string]string{"deployment.environment.name": "prod", "k8s.pod.name": "checkout-1"}, "prod"},
		{"只有旧名", map[string]string{"deployment.environment": "dev", "k8s.pod.name": "checkout-2"}, "dev"},
		{"新旧都有：认新名", map[string]string{"deployment.environment.name": "prod", "deployment.environment": "staging"}, "prod"},
		{"新名为空：认旧名", map[string]string{"deployment.environment.name": "", "deployment.environment": "staging"}, "staging"},
		{"都没有环境：未标环境（空串），不从命名空间推", map[string]string{"service.namespace": "shop", "k8s.namespace.name": "shop-dev"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ResAttrEnvironment.From(c.attrs); got != c.env {
				t.Errorf("环境 = %q，want %q", got, c.env)
			}
		})
	}
}

func TestSplitWorkloadRef(t *testing.T) {
	for in, want := range map[string][2]string{
		"Deployment/checkout": {"Deployment", "checkout"},
		"":                    {"", ""},
		"/":                   {"", ""},
		"Deployment/":         {"", ""},
		"checkout":            {"", ""},
	} {
		if k, n := SplitWorkloadRef(in); k != want[0] || n != want[1] {
			t.Errorf("%q → %s/%s，want %v", in, k, n, want)
		}
	}
}

// 对照表里每一项名字唯一，环境有新旧两个名字
func TestResourceAttrs_Table(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range ResourceAttrs() {
		for _, n := range a.Names() {
			if seen[n] {
				t.Errorf("名字重复：%s", n)
			}
			seen[n] = true
		}
	}
	if got := ResAttrEnvironment.Names(); len(got) != 2 || got[0] != "deployment.environment.name" || got[1] != "deployment.environment" {
		t.Errorf("环境的名字：%v", got)
	}
}

// RPC：旧约定（rpc.system + rpc.service + rpc.method）与现行约定（rpc.system.name + 全名 rpc.method）认出同一个操作
func TestRPC_NewAndLegacyConventions(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]string
		op    string
		rpc   *SpanRPC
	}{
		{"旧约定", map[string]string{"rpc.system": "grpc", "rpc.service": "shop.Checkout", "rpc.method": "Pay"}, "shop.Checkout/Pay", &SpanRPC{System: "grpc", Service: "shop.Checkout", Method: "Pay"}},
		{"现行约定：rpc.method 是全名", map[string]string{"rpc.system.name": "grpc", "rpc.method": "shop.Checkout/Pay"}, "shop.Checkout/Pay", &SpanRPC{System: "grpc", Service: "shop.Checkout", Method: "Pay"}},
		{"现行约定：没有服务部分", map[string]string{"rpc.system.name": "jsonrpc", "rpc.method": "ping"}, "ping", &SpanRPC{System: "jsonrpc", Method: "ping"}},
		{"有 rpc.method 但不是远程调用（没有系统也没有服务）：按段名", map[string]string{"rpc.method": "x"}, "span-name", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := OperationOf(SpanKindClient, "span-name", c.attrs); got != c.op {
				t.Errorf("操作名 = %q，want %q", got, c.op)
			}
			got := RPCOf(c.attrs)
			if (got == nil) != (c.rpc == nil) || (got != nil && *got != *c.rpc) {
				t.Errorf("RPCOf = %+v，want %+v", got, c.rpc)
			}
		})
	}
}

func TestClientGRPCStatusNameList(t *testing.T) {
	want := []string{"INVALID_ARGUMENT", "NOT_FOUND", "ALREADY_EXISTS", "PERMISSION_DENIED", "FAILED_PRECONDITION", "OUT_OF_RANGE", "UNAUTHENTICATED"}
	got := ClientGRPCStatusNameList()
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 个：%s，want %s", i, got[i], want[i])
		}
	}
}

// 按服务筛：命名空间、环境；旧版 Agent 的行不带命名空间时只按服务名认
func TestOperationsOf_Scope(t *testing.T) {
	dev, none := "dev", ""
	ops := []OperationStats{
		{ServiceName: "checkout", Namespace: "shop", Environment: "dev", OperationName: "GET /a"},
		{ServiceName: "checkout", Namespace: "shop", Environment: "prod", OperationName: "GET /a"},
		{ServiceName: "checkout", Namespace: "shop-b", OperationName: "GET /a"},
		{ServiceName: "gateway", Namespace: "shop", OperationName: "GET /b"},
	}
	if got := OperationsOf(ops, "checkout", ServiceScope{Namespace: "shop"}); len(got) != 2 {
		t.Errorf("命名空间 shop 的两个环境：%+v", got)
	}
	if got := OperationsOf(ops, "checkout", ServiceScope{Namespace: "shop", Env: &dev}); len(got) != 1 || got[0].Environment != "dev" {
		t.Errorf("只要 dev：%+v", got)
	}
	if got := OperationsOf(ops, "checkout", ServiceScope{Namespace: "shop-b", Env: &none}); len(got) != 1 || got[0].Namespace != "shop-b" {
		t.Errorf("只要未标环境：%+v", got)
	}
	legacy := []OperationStats{{ServiceName: "checkout", OperationName: "GET /a"}}
	if got := OperationsOf(legacy, "checkout", ServiceScope{Namespace: "shop"}); len(got) != 1 {
		t.Errorf("旧版 Agent 不带命名空间：按服务名认（与以前一样）：%+v", got)
	}
}
