package charttest

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	"AtlHyper/model_v3/middleware"
)

// 中间件的账号：没有建 Secret 照样起；只有 Station 与生成配置的那一步看得到 Secret，采集器读抄出来的那一份，别的容器都没有
func TestStation_MiddlewareAccounts(t *testing.T) {
	spec := stationOf(t, mustRender(t, render{cluster: newFakeCluster(t)})).Spec.Template.Spec
	for _, v := range spec.Volumes {
		switch v.Name {
		case "middleware-accounts":
			if v.Secret == nil || v.Secret.SecretName != middleware.AccountsSecret || v.Secret.Optional == nil || !*v.Secret.Optional {
				t.Errorf("账号挂的是 %+v，应当是可有可无的 %s", v.VolumeSource, middleware.AccountsSecret)
			}
		case "collector-accounts":
			if v.EmptyDir == nil || v.EmptyDir.Medium != corev1.StorageMediumMemory {
				t.Error("抄给采集器的那一份要只在内存里，不写到盘上")
			}
		}
	}
	want := map[string]map[string]bool{ // 容器 → 卷 → 只读
		"render-collector-config": {"middleware-accounts": true, "collector-accounts": false},
		"station":                 {"middleware-accounts": true},
		"collector":               {"collector-accounts": true},
	}
	for _, c := range append(spec.InitContainers, spec.Containers...) {
		paths, dirs := map[string]string{}, map[string]string{}
		for _, m := range c.VolumeMounts {
			if m.Name != "middleware-accounts" && m.Name != "collector-accounts" {
				continue
			}
			if readOnly, ok := want[c.Name][m.Name]; !ok || readOnly != m.ReadOnly {
				t.Errorf("%s 挂了 %s（只读 = %v）", c.Name, m.Name, m.ReadOnly)
			}
			delete(want[c.Name], m.Name)
			paths[m.Name] = m.MountPath
		}
		for _, e := range c.Env {
			dirs[e.Name] = e.Value
		}
		if dirs["STATION_MIDDLEWARE_ACCOUNTS_DIR"] != paths["middleware-accounts"] {
			t.Errorf("%s 去 %q 读账号，挂在 %q", c.Name, dirs["STATION_MIDDLEWARE_ACCOUNTS_DIR"], paths["middleware-accounts"])
		}
		if c.Name == "render-collector-config" && dirs["STATION_COLLECTOR_SECRETS_DIR"] != paths["collector-accounts"] {
			t.Errorf("账号抄到 %q，挂在 %q", dirs["STATION_COLLECTOR_SECRETS_DIR"], paths["collector-accounts"])
		}
	}
	for name, left := range want {
		if len(left) > 0 {
			t.Errorf("%s 没有挂 %v", name, left)
		}
	}
}
