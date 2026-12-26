package charttest

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

// goMemLimit 一个 Deployment 的容器上的 GOMEMLIMIT；没有设时为空串
func goMemLimit(t *testing.T, ms manifests, name string) (value string, container corev1.Container) {
	t.Helper()
	container = get[*appsv1.Deployment](t, ms, "Deployment", name).Spec.Template.Spec.Containers[0]
	for _, e := range container.Env {
		if e.Name == "GOMEMLIMIT" {
			value = e.Value
		}
	}
	return value, container
}

// 主控与 Agent 的 GOMEMLIMIT 跟着内存上限走（九成），用户改了上限也跟着变；没有上限时不设
func TestGoMemLimit_FollowsLimit(t *testing.T) {
	for _, tc := range []struct {
		name, set, agent, controller string
	}{
		{"默认", "", "460MiB", "460MiB"},
		{"改成 1Gi", "station.resources.limits.memory=1Gi", "921MiB", "460MiB"},
		{"带小数", "station.resources.limits.memory=1.5Gi", "1382MiB", "460MiB"},
		{"十进制单位", "master.resources.limits.memory=1000M", "460MiB", "858MiB"},
		{"只写字节数", "station.resources.limits.memory=536870912", "460MiB", "460MiB"},
		{"去掉上限", "station.resources.limits.memory=null", "", "460MiB"},
		{"整个去掉", "station.resources=null", "", "460MiB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := render{set: []string{"secrets.existingSecret=own"}}
			if tc.set != "" {
				r.set = append(r.set, tc.set)
			}
			ms := mustRender(t, r)
			if got, _ := goMemLimit(t, ms, "atlhyper-agent"); got != tc.agent {
				t.Errorf("Agent 的 GOMEMLIMIT = %q，期望 %q", got, tc.agent)
			}
			if got, _ := goMemLimit(t, ms, "atlhyper-controller"); got != tc.controller {
				t.Errorf("主控的 GOMEMLIMIT = %q，期望 %q", got, tc.controller)
			}
		})
	}
}

// 用户自己在 extraEnv 里写了 GOMEMLIMIT：只留他写的那一个，不出现两份
func TestGoMemLimit_OwnValueWins(t *testing.T) {
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=own"}, values: "station:\n  extraEnv:\n    - { name: GOMEMLIMIT, value: 300MiB }\n"})
	got, container := goMemLimit(t, ms, "atlhyper-agent")
	n := 0
	for _, e := range container.Env {
		if e.Name == "GOMEMLIMIT" {
			n++
		}
	}
	if got != "300MiB" || n != 1 {
		t.Errorf("用户自己写的为准：%q，共 %d 份", got, n)
	}
}

// Agent 默认的内存上限：512 MiB（3000 个 Pod 量过要 384 MiB）
func TestAgentMemoryLimit_Default(t *testing.T) {
	_, container := goMemLimit(t, mustRender(t, render{set: []string{"secrets.existingSecret=own"}}), "atlhyper-agent")
	if got := container.Resources.Limits.Memory().String(); got != "512Mi" {
		t.Errorf("Agent 的内存上限 = %s", got)
	}
}
