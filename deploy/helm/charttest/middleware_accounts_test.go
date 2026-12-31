package charttest

import (
	"testing"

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
		}
	}
	want := map[string]map[string]bool{ // 容器 → 卷 → 只读
		"station":   {"middleware-accounts": true},
		"collector": {"middleware-accounts": true},
	}
	for _, c := range append(spec.InitContainers, spec.Containers...) {
		paths, dirs := map[string]string{}, map[string]string{}
		for _, m := range c.VolumeMounts {
			if m.Name != "middleware-accounts" {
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
	}
	for name, left := range want {
		if len(left) > 0 {
			t.Errorf("%s 没有挂 %v", name, left)
		}
	}
}
