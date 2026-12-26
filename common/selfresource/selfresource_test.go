package selfresource

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"AtlHyper/common/buildinfo"
)

func TestEnvironmentFromNamespace(t *testing.T) {
	cases := map[string]string{"atlhyper-qa": "qa", "atlhyper-staging": "staging", "atlhyper": "", "monitoring": "", "": "", "atlhyperx-dev": ""}
	for ns, want := range cases {
		if got := EnvironmentFromNamespace(ns); got != want {
			t.Errorf("%q → %q, want %q", ns, got, want)
		}
	}
}

// 实例：Pod 名优先；没有时主机名或生成的（总有一个）；版本不知道时不报
func TestResolve(t *testing.T) {
	id := Resolve(Inputs{K8sNamespace: "atlhyper-qa", PodName: "p-1", Version: "dev-0000000"})
	if id.ServiceNamespace != "atlhyper-qa" || id.Environment != "qa" || id.InstanceID != "p-1" || id.Version != "dev-0000000" {
		t.Errorf("%+v", id)
	}
	id = Resolve(Inputs{Version: buildinfo.Unknown})
	if id.InstanceID == "" || id.Version != "" || id.ServiceNamespace != "" {
		t.Errorf("不在集群里：实例总有一个、不知道的不报，%+v", id)
	}
	if m := Missing(id.Attributes()); !slices.Equal(m, []string{"deployment.environment.name", "service.namespace", "service.version"}) {
		t.Errorf("缺的标准项：%v", m)
	}
	// 阳性对照：都有时不缺
	if m := Missing(Resolve(Inputs{K8sNamespace: "atlhyper-qa", Version: "v1"}).Attributes()); len(m) != 0 {
		t.Errorf("都有时不缺：%v", m)
	}
}

// 没配 Pod 名时：在集群里（挂着服务账号）取容器的主机名，它就是 Pod 名；不在集群里为空，不把本机的名字当成 Pod
func TestK8sPodNameOr(t *testing.T) {
	host, err := os.Hostname()
	if err != nil || host == "" {
		t.Skip("这台机器没有主机名")
	}
	mounted := filepath.Join(t.TempDir(), "namespace")
	if err := os.WriteFile(mounted, []byte("shop"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, configured, file, want string }{
		{"配了就用配的", "agent-0", mounted, "agent-0"},
		{"在集群里没配", "", mounted, host},
		{"不在集群里", "", mounted + "-missing", ""},
	} {
		if got := podNameOr(c.configured, c.file); got != c.want {
			t.Errorf("%s：%q，要 %q", c.name, got, c.want)
		}
	}
}
