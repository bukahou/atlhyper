package charttest

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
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

type memory struct{ requests, limits resource.Quantity }

// memoryOf 每台节点上一共申请多少、上限多少（一台节点：主控、Station、一个 Agent）
func memoryOf(t *testing.T, ms manifests) (total memory, each map[string]memory) {
	t.Helper()
	each = map[string]memory{}
	for component, spec := range podSpecs(t, ms) {
		for _, c := range append(append([]corev1.Container{}, spec.InitContainers...), spec.Containers...) {
			if len(spec.InitContainers) > 0 && c.RestartPolicy == nil && !isMain(spec, c) { // 跑完就退出的，不和别的一起占
				continue
			}
			m := memory{*c.Resources.Requests.Memory(), *c.Resources.Limits.Memory()}
			each[component+"/"+c.Name] = m
			total.requests.Add(m.requests)
			total.limits.Add(m.limits)
		}
	}
	return total, each
}

func isMain(spec corev1.PodSpec, c corev1.Container) bool {
	for _, m := range spec.Containers {
		if m.Name == c.Name {
			return true
		}
	}
	return false
}

func mib(q resource.Quantity) int64 { return q.Value() >> 20 }

// 小集群的一档：一台机器上申请的内存合计约 0.8 GiB，上限合计不到 3 GiB；采集器、ClickHouse 自己的上限跟着降
func TestSize_Small(t *testing.T) {
	standard, _ := memoryOf(t, mustRender(t, render{set: []string{"secrets.existingSecret=own"}}))
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=own", "size=small"}})
	small, each := memoryOf(t, ms)
	if got := mib(standard.requests); got < 2700 {
		t.Errorf("默认的一档变了：申请 %d MiB", got)
	}
	if got := mib(small.requests); got < 700 || got > 850 {
		t.Errorf("申请 %d MiB，应当约 800：%v", got, describe(each))
	}
	if got := mib(small.limits); got > 3072 {
		t.Errorf("上限合计 %d MiB：%v", got, describe(each))
	}
	if got, _ := goMemLimit(t, ms, "station", "collector"); got != "460MiB" {
		t.Errorf("采集器的 GOMEMLIMIT = %q", got)
	}
	env := map[string]string{}
	for _, e := range append(containerOf(t, ms, "station", "render-collector-config").Env, containerOf(t, ms, "station", "station").Env...) {
		env[e.Name] = e.Value
	}
	for name, want := range map[string]string{"STATION_COLLECTOR_MEMORY_LIMIT_MIB": "358", "STATION_COLLECTOR_QUEUE_SIZE": "200", "AGENT_CLICKHOUSE_QUERY_MEMORY_MIB": "768"} {
		if env[name] != want {
			t.Errorf("%s = %q，应当是 %s", name, env[name], want)
		}
	}
	// 存储卷不跟着变：装好之后换成这一档，K8s 不让卷变小
	for _, size := range []string{"", "small"} {
		if got := volumeSizes(t, mustRender(t, render{set: []string{"secrets.existingSecret=own", "size=" + size}})); fmt.Sprint(got) != "[1Gi 20Gi]" {
			t.Errorf("size=%q 的卷：%v", size, got)
		}
	}
}

func volumeSizes(t *testing.T, ms manifests) (sizes []string) {
	t.Helper()
	for _, m := range ms {
		if claim, ok := m.object.(*corev1.PersistentVolumeClaim); ok {
			sizes = append(sizes, claim.Spec.Resources.Requests.Storage().String())
		}
	}
	slices.Sort(sizes)
	return sizes
}

func describe(each map[string]memory) string {
	var out []string
	for name, m := range each {
		out = append(out, fmt.Sprintf("%s 申请 %s 上限 %s", name, m.requests.String(), m.limits.String()))
	}
	return strings.Join(out, "；")
}

// 用户自己写了的那几项照他写的，其余的才换；标准那一档的数在模板里另有一份，要与 values.yaml 一样
func TestSize_OwnValuesWin(t *testing.T) {
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=own", "size=small", "station.clickhouse.resources.limits.memory=3Gi", "master.resources=null"}})
	if got := containerOf(t, ms, "station", "clickhouse").Resources; got.Limits.Memory().String() != "3Gi" || got.Requests.Memory().String() != "448Mi" {
		t.Errorf("ClickHouse：%+v", got)
	}
	if got := containerOf(t, ms, "controller", "controller").Resources; len(got.Limits)+len(got.Requests) != 0 {
		t.Errorf("用户把主控的整个去掉了：%+v", got)
	}
	standard := mustRender(t, render{set: []string{"secrets.existingSecret=own"}})
	small := mustRender(t, render{set: []string{"secrets.existingSecret=own", "size=small"}})
	for _, c := range [][2]string{{"controller", "controller"}, {"station", "station"}, {"station", "collector"}, {"station", "clickhouse"}, {"agent", "node-exporter"}, {"agent", "collector"}} {
		a, b := containerOf(t, standard, c[0], c[1]).Resources, containerOf(t, small, c[0], c[1]).Resources
		if a.Requests.Memory().Cmp(*b.Requests.Memory()) < 0 || a.Limits.Memory().Cmp(*b.Limits.Memory()) <= 0 {
			t.Errorf("%s/%s 没有变小（模板里标准那一档与 values.yaml 不一样时就认不出是没改过）：%+v → %+v", c[0], c[1], a, b)
		}
	}
}

func TestSize_Unknown(t *testing.T) {
	if _, err := (render{set: []string{"secrets.existingSecret=own", "size=tiny"}}).run(t); err == nil {
		t.Error("不认识的一档要当场说")
	}
}
