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

// 常见 K8s 事件消息的形状（调度、挂卷、拉镜像、控制器建 Pod / 扩缩、探针；名字与地址是占位）：
// 同一件事再出现一次要归同一类。K8s 改了消息格式、或改了上面的可变部分时这里会报出来
func TestEventMessageClass_CommonShapesRegression(t *testing.T) {
	for _, c := range []struct{ name, a, b string }{
		{"调度失败（预选与抢占两段）",
			`0/3 nodes are available: 1 node(s) had untolerated taint {node-role.kubernetes.io/control-plane: }, 2 Insufficient memory. preemption: 0/3 nodes are available: 1 Preemption is not helpful for scheduling, 2 No preemption victims found for incoming pod.`,
			`0/3 nodes are available: 1 node(s) had untolerated taint {node-role.kubernetes.io/control-plane: }, 2 Insufficient memory. preemption: 0/3 nodes are available: 1 Preemption is not helpful for scheduling, 2 No preemption victims found for incoming pod.`},
		{"挂卷失败（卷名带 UUID）",
			`MountVolume.SetUp failed for volume "pvc-00000000-0000-0000-0000-000000000001" : rpc error: code = Internal desc = mount failed: exit status 32`,
			`MountVolume.SetUp failed for volume "pvc-00000000-0000-0000-0000-000000000002" : rpc error: code = Internal desc = mount failed: exit status 32`},
		{"拉镜像找不到",
			`Failed to pull image "registry.example.com/shop/web:v1": rpc error: code = NotFound desc = failed to pull and unpack image "registry.example.com/shop/web:v1": failed to resolve reference "registry.example.com/shop/web:v1": registry.example.com/shop/web:v1: not found`,
			`Failed to pull image "registry.example.com/shop/web:v1": rpc error: code = NotFound desc = failed to pull and unpack image "registry.example.com/shop/web:v1": failed to resolve reference "registry.example.com/shop/web:v1": registry.example.com/shop/web:v1: not found`},
		{"ReplicaSet 建 Pod（随机后缀）", `Created pod: checkout-7d9f8c6b5d-x2k4p`, `Created pod: checkout-7d9f8c6b5d-q8w7z`},
		{"Deployment 扩缩（模板哈希）", `Scaled up replica set checkout-7d9f8c6b5d to 3 from 2`, `Scaled up replica set checkout-5c8b9d7f6d to 3 from 2`},
		{"探针超时（Pod 地址）",
			`Readiness probe failed: Get "http://10.0.0.5:8080/healthz": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`,
			`Readiness probe failed: Get "http://10.0.0.9:8080/healthz": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`},
	} {
		if EventMessageClass(c.a) != EventMessageClass(c.b) {
			t.Errorf("%s：应为同一类\n  %q\n  %q", c.name, c.a, c.b)
		}
	}
}
