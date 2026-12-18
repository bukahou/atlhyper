package cluster

import "testing"

func TestEventMessageClass_SameClass(t *testing.T) {
	cases := []struct{ name, a, b string }{
		{"Pod 名后缀", `Error creating: pods "checkout-7d9f8c6b5d-x2k4p" is forbidden: exceeded quota`, `Error creating: pods "checkout-7d9f8c6b5d-q8w7z" is forbidden: exceeded quota`},
		{"进程号与大小", "Memory cgroup out of memory: Killed process 12345 (app) total-vm:204800kB", "Memory cgroup out of memory: Killed process 67890 (app) total-vm:409600kB"},
		{"地址", `Readiness probe failed: Get "http://10.0.0.5:8080/health": dial tcp 10.0.0.5:8080: connect: connection refused`, `Readiness probe failed: Get "http://10.0.0.9:8080/health": dial tcp 10.0.0.9:8080: connect: connection refused`},
		{"时间与 UUID", "lease 00000000-0000-0000-0000-000000000001 expired at 2026-01-01T00:00:00Z", "lease 00000000-0000-0000-0000-000000000002 expired at 2026-01-02T03:04:05.123+09:00"},
		{"摘要", "pull sha256:0123456789abcdef0123456789abcdef failed", "pull sha256:fedcba9876543210fedcba9876543210 failed"},
		{"K8s 合并相似事件的前缀", "(combined from similar events): Error: ImagePullBackOff", "Error: ImagePullBackOff"},
		{"完全相同", "Back-off restarting failed container app", "Back-off restarting failed container app"},
	}
	for _, c := range cases {
		if EventMessageClass(c.a) != EventMessageClass(c.b) {
			t.Errorf("%s：应为同一类\n  %q\n  %q", c.name, c.a, c.b)
		}
	}
}

func TestEventMessageClass_DifferentClass(t *testing.T) {
	cases := []struct{ name, a, b string }{
		{"拉取被限流与之后的退避", "Failed to pull image: 429 Too Many Requests", "Error: ImagePullBackOff"},
		{"状态码不同", "Liveness probe failed: HTTP probe failed with statuscode: 500", "Liveness probe failed: HTTP probe failed with statuscode: 503"},
		{"可用节点计数不同", "0/3 nodes are available: 3 Insufficient cpu.", "0/3 nodes are available: 3 Insufficient memory."},
		{"普通单词不当后缀", "pods is forbidden: exceeded quota: shop-quota", "pods is forbidden: exceeded quota: shop-limit"},
	}
	for _, c := range cases {
		if EventMessageClass(c.a) == EventMessageClass(c.b) {
			t.Errorf("%s：应为不同类\n  %q\n  %q", c.name, c.a, c.b)
		}
	}
}
