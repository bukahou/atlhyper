package selfresource

import (
	"slices"
	"testing"

	"AtlHyper/common/buildinfo"
)

func TestEnvironmentFromNamespace(t *testing.T) {
	cases := map[string]string{"atlhyper-dev": "dev", "atlhyper-staging": "staging", "atlhyper": "", "monitoring": "", "": "", "atlhyperx-dev": ""}
	for ns, want := range cases {
		if got := EnvironmentFromNamespace(ns); got != want {
			t.Errorf("%q → %q, want %q", ns, got, want)
		}
	}
}

// 实例：Pod 名优先；没有时主机名或生成的（总有一个）；版本不知道时不报
func TestResolve(t *testing.T) {
	id := Resolve(Inputs{K8sNamespace: "atlhyper-dev", PodName: "p-1", Version: "dev-0000000"})
	if id.ServiceNamespace != "atlhyper-dev" || id.Environment != "dev" || id.InstanceID != "p-1" || id.Version != "dev-0000000" {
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
	if m := Missing(Resolve(Inputs{K8sNamespace: "atlhyper-dev", Version: "v1"}).Attributes()); len(m) != 0 {
		t.Errorf("都有时不缺：%v", m)
	}
}
