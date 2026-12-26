package charttest

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// logsOf 打开容器日志之后的 Agent：它的 Pod 与采集器的配置
func logsOf(t *testing.T, r render) (corev1.PodSpec, collectorConfig) {
	t.Helper()
	ms := mustRender(t, r)
	return agentOf(t, ms), agentCollectorOf(t, ms)
}

// mountedFrom 容器里的一个路径来自节点上的哪里、能不能写；没有挂时为空
func mountedFrom(spec corev1.PodSpec, c corev1.Container, inside string) (host string, hostType corev1.HostPathType, readOnly bool) {
	for _, m := range c.VolumeMounts {
		if inside != m.MountPath && !strings.HasPrefix(inside, m.MountPath+"/") {
			continue
		}
		for _, v := range spec.Volumes {
			if v.Name == m.Name && v.HostPath != nil {
				if v.HostPath.Type != nil {
					hostType = *v.HostPath.Type
				}
				return path.Join(v.HostPath.Path, strings.TrimPrefix(inside, m.MountPath)), hostType, m.ReadOnly
			}
		}
	}
	return "", "", false
}

// 点名的命名空间才读；采集器要读的文件挂进来了、挂在原来的位置、只读；
// 读到哪了记在节点上自己的目录里（换一个 Pod 还在），写得进去
func TestContainerLogs_CollectorCanReadAndRemember(t *testing.T) {
	spec, c := logsOf(t, variants(t)["container-logs"])
	i := slices.IndexFunc(spec.Containers, func(c corev1.Container) bool { return c.Name == "collector" })
	collector := spec.Containers[i]
	files, _ := c.Receivers["file_log/containers"]["include"].([]any)
	for _, namespace := range []string{"shop", "billing"} {
		if !slices.ContainsFunc(files, func(f any) bool { return strings.Contains(fmt.Sprint(f), "/"+namespace+"_") }) {
			t.Errorf("没有读 %s 的日志：%v", namespace, files)
		}
	}
	for _, f := range files {
		if host, _, readOnly := mountedFrom(spec, collector, path.Dir(fmt.Sprint(f))); host != path.Dir(fmt.Sprint(f)) || !readOnly {
			t.Errorf("%v 在节点上是 %q（只读 = %v）：要原样、只读地挂进来", f, host, readOnly)
		}
	}
	positions := fmt.Sprint(c.Extensions["file_storage/log_positions"]["directory"])
	host, hostType, readOnly := mountedFrom(spec, collector, positions)
	if host == "" || hostType != corev1.HostPathDirectoryOrCreate || readOnly {
		t.Errorf("读到哪了记在 %s，在节点上是 %q（%s，只读 = %v）：要是节点上能写的目录，没有时建出来", positions, host, hostType, readOnly)
	}

	// 日志文件是 0640 root:root：采集器的用户不变，组换成 root；只有它换
	if user, group := runsAs(spec, collector); user != identities["collector"] || group != 0 {
		t.Errorf("采集器的身份是 %d:%d", user, group)
	}
	if sc := collector.SecurityContext; sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation || !*sc.ReadOnlyRootFilesystem || !slices.Equal(sc.Capabilities.Drop, []corev1.Capability{"ALL"}) {
		t.Errorf("别的限制要照旧：%+v", sc)
	}
	for _, other := range spec.Containers {
		if user, group := runsAs(spec, other); other.Name != "collector" && (user != identities[other.Name] || group != user) {
			t.Errorf("%s 的身份不该变：%d:%d", other.Name, user, group)
		}
	}

	// 新建出来的目录归 root、别人写不进：采集器起来之前先放开给它的组
	j := slices.IndexFunc(spec.InitContainers, func(c corev1.Container) bool { return c.Name == "log-position-dir" })
	if j < 0 {
		t.Fatalf("没有先准备那个目录：%v", containerNames(spec.InitContainers))
	}
	prepare := spec.InitContainers[j]
	if prepared, _, readOnly := mountedFrom(spec, prepare, positions); prepared != host || readOnly || len(prepare.VolumeMounts) != 1 {
		t.Errorf("准备的是 %q（只读 = %v），采集器用的是 %q；别的什么都不该挂：%+v", prepared, readOnly, host, prepare.VolumeMounts)
	}
	if !slices.Equal(prepare.Command, []string{"chmod", "0770", positions}) {
		t.Errorf("准备的命令是 %v", prepare.Command)
	}
	if sc := prepare.SecurityContext; *sc.RunAsUser != 0 || sc.RunAsNonRoot == nil || *sc.RunAsNonRoot || *sc.AllowPrivilegeEscalation || !*sc.ReadOnlyRootFilesystem || !slices.Equal(sc.Capabilities.Drop, []corev1.Capability{"ALL"}) {
		t.Errorf("要用 root 改目录，除此以外什么都不给：%+v", sc)
	}
}

// 同一台节点上装两套时各记各的：用同一个目录，后起来的那个采集器打不开记录、起不来
func TestContainerLogs_EachInstallationHasItsOwnPositions(t *testing.T) {
	seen := map[string]string{}
	installations := []render{{}, {release: "second-atlhyper"}, {namespace: "other"}, {release: "b-c", namespace: "a"}, {release: "c", namespace: "a-b"}}
	for _, r := range installations {
		r.set = []string{"secrets.existingSecret=s", "agent.containerLogs.namespaces={shop}"}
		out, err := r.run(t)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range parseManifests(t, out) {
			if m.kind != "DaemonSet" {
				continue
			}
			for _, v := range podTemplate(m.object).Spec.Volumes {
				if v.Name != "log-positions" {
					continue
				}
				if other := seen[v.HostPath.Path]; other != "" {
					t.Errorf("%s/%s 与 %s 用了同一个目录 %s", m.namespace, m.name, other, v.HostPath.Path)
				}
				seen[v.HostPath.Path] = m.namespace + "/" + m.name
			}
		}
	}
	if len(seen) != len(installations) {
		t.Errorf("应当有 %d 个目录：%v", len(installations), seen)
	}
}

// 默认不收：不多挂目录、不多给权限、不多起容器
func TestContainerLogs_OffByDefault(t *testing.T) {
	spec, c := logsOf(t, render{cluster: newFakeCluster(t)})
	if c.Receivers["file_log/containers"] != nil {
		t.Error("没点名命名空间，不该读日志")
	}
	for _, v := range spec.Volumes {
		if v.Name == "pod-logs" || v.Name == "log-positions" {
			t.Errorf("没开时不该挂 %s", v.Name)
		}
	}
	for _, container := range allContainers(spec) {
		if user, group := runsAs(spec, container); user == 0 || group == 0 {
			t.Errorf("没开时 %s 不该用 root：%d:%d", container.Name, user, group)
		}
	}
}

// 没有 node-exporter 可抓、只收容器日志：照样装 Agent，里面只有采集器，不看节点的进程与别的文件；
// 装完的说明仍然要说没有节点指标
func TestContainerLogs_WithoutNodeExporter(t *testing.T) {
	r := render{set: []string{"secrets.existingSecret=s", "agent.nodeExporter.enabled=false", "agent.kubelet.enabled=false", "agent.containerLogs.namespaces={shop}"}}
	spec, c := logsOf(t, r)
	if got := containerNames(spec.Containers); !slices.Equal(got, []string{"collector"}) {
		t.Errorf("容器是 %v", got)
	}
	var fromNode []string
	for _, v := range spec.Volumes {
		if v.HostPath != nil {
			fromNode = append(fromNode, v.Name)
		}
	}
	if spec.HostPID || !slices.Equal(fromNode, []string{"pod-logs", "log-positions"}) {
		t.Errorf("只该挂日志要的两个目录：%v，看得到节点的进程 = %v", fromNode, spec.HostPID)
	}
	if c.scrapeJob("node-exporter") != nil || len(c.Service.Pipelines) != 1 {
		t.Errorf("只该有日志一条管道：%s", c.raw)
	}
	if !strings.Contains(notes(t, r), "Node metrics are not collected") {
		t.Error("没有节点指标，说明里要写")
	}
}
