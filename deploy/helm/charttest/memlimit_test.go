package charttest

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// goMemLimit 一个容器上的 GOMEMLIMIT；没有设时为空串
func goMemLimit(t *testing.T, ms manifests, component, name string) (value string, container corev1.Container) {
	t.Helper()
	container = containerOf(t, ms, component, name)
	for _, e := range container.Env {
		if e.Name == "GOMEMLIMIT" {
			value = e.Value
		}
	}
	return value, container
}

// 主控、Station、采集器的 GOMEMLIMIT 跟着内存上限走（九成），用户改了上限也跟着变；没有上限时不设
func TestGoMemLimit_FollowsLimit(t *testing.T) {
	for _, tc := range []struct {
		name, set, station, controller, collector string
	}{
		{"默认", "", "460MiB", "460MiB", "2764MiB"},
		{"改成 1Gi", "station.resources.limits.memory=1Gi", "921MiB", "460MiB", "2764MiB"},
		{"带小数", "station.collector.resources.limits.memory=1.5Gi", "460MiB", "460MiB", "1382MiB"},
		{"十进制单位", "master.resources.limits.memory=1000M", "460MiB", "858MiB", "2764MiB"},
		{"只写字节数", "station.resources.limits.memory=536870912", "460MiB", "460MiB", "2764MiB"},
		{"去掉上限", "station.resources.limits.memory=null", "", "460MiB", "2764MiB"},
		{"整个去掉", "station.resources=null", "", "460MiB", "2764MiB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := render{set: []string{"secrets.existingSecret=own"}}
			if tc.set != "" {
				r.set = append(r.set, tc.set)
			}
			ms := mustRender(t, r)
			if got, _ := goMemLimit(t, ms, "station", "station"); got != tc.station {
				t.Errorf("Station 的 GOMEMLIMIT = %q，期望 %q", got, tc.station)
			}
			if got, _ := goMemLimit(t, ms, "controller", "controller"); got != tc.controller {
				t.Errorf("主控的 GOMEMLIMIT = %q，期望 %q", got, tc.controller)
			}
			if got, _ := goMemLimit(t, ms, "station", "collector"); got != tc.collector {
				t.Errorf("采集器的 GOMEMLIMIT = %q，期望 %q", got, tc.collector)
			}
		})
	}
}

// 用户自己在 extraEnv 里写了 GOMEMLIMIT：只留他写的那一个，不出现两份
func TestGoMemLimit_OwnValueWins(t *testing.T) {
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=own"}, values: "station:\n  extraEnv:\n    - { name: GOMEMLIMIT, value: 300MiB }\n"})
	got, container := goMemLimit(t, ms, "station", "station")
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

// Station 默认的内存上限：512 MiB（3000 个 Pod 量过要 384 MiB）
func TestStationMemoryLimit_Default(t *testing.T) {
	_, container := goMemLimit(t, mustRender(t, render{set: []string{"secrets.existingSecret=own"}}), "station", "station")
	if got := container.Resources.Limits.Memory().String(); got != "512Mi" {
		t.Errorf("Station 的内存上限 = %s", got)
	}
}
