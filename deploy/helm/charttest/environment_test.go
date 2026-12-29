package charttest

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func podSpecs(t *testing.T, ms manifests) map[string]corev1.PodSpec {
	t.Helper()
	out := map[string]corev1.PodSpec{}
	for _, m := range ms {
		if template := podTemplate(m.object); template != nil {
			out[strings.TrimPrefix(m.name, releaseName+"-")] = template.Spec
		}
	}
	if len(out) < 2 {
		t.Fatalf("应当至少有主控与 Station：%v", ms.ids())
	}
	return out
}

// 集群里有 Windows 节点时，几样都只上 Linux 的：不写的话 Agent 会一直卡在 Windows 节点上
func TestScheduling_OnlyLinux(t *testing.T) {
	eachVariant(t, func(t *testing.T, ms manifests) {
		for component, spec := range podSpecs(t, ms) {
			if spec.NodeSelector["kubernetes.io/os"] != "linux" {
				t.Errorf("%s 没有限定 Linux 节点：%v", component, spec.NodeSelector)
			}
		}
	})
	if spec := podSpecs(t, mustRender(t, variants(t)["exposed"]))["station"]; spec.NodeSelector["disk"] != "ssd" {
		t.Errorf("用户自己写的也要留着：%v", spec.NodeSelector)
	}
}

// ClickHouse 起来之前先看 CPU：排在 Station 后面，它不过时 K8s 的状态照样报；要核的是真的要装的那个镜像
func TestClickhouse_CPUCheckedFirst(t *testing.T) {
	const image = "docker.io/clickhouse/clickhouse-server:26.8"
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=own", "station.clickhouse.image=" + image}})
	c := containerOf(t, ms, "station", "check-clickhouse-cpu")
	if got := strings.Join(c.Args, " "); got != "check-clickhouse-cpu --image "+image {
		t.Errorf("参数：%s", got)
	}
	if c.TerminationMessagePolicy != corev1.TerminationMessageFallbackToLogsOnError {
		t.Error("不过时原因要能在 kubectl describe 里看到")
	}
}
