package charttest

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

// isSidecar 写在启动前那一段、但和主容器一起一直跑的
func isSidecar(c corev1.Container) bool {
	return c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways
}

// longRunning 一直跑着的容器：主容器与 sidecar
func longRunning(spec corev1.PodSpec) []corev1.Container {
	out := slices.Clone(spec.Containers)
	for _, c := range spec.InitContainers {
		if isSidecar(c) {
			out = append(out, c)
		}
	}
	return out
}

func stationOf(t *testing.T, ms manifests) *appsv1.StatefulSet {
	t.Helper()
	return get[*appsv1.StatefulSet](t, ms, "StatefulSet", releaseName+"-station")
}

func containerNames(containers []corev1.Container) (names []string) {
	for _, c := range containers {
		names = append(names, c.Name)
	}
	return names
}

// Station 里有哪几个容器、先后次序：生成配置 → Station 自己 → 看 CPU 跑不跑得了 ClickHouse → ClickHouse → 采集器。
// Station 排在存储前面：存储起不来时 K8s 的状态照样报得出去，集群不会从页面上掉线。
// ClickHouse 的启动探针过了才起采集器：没有它，采集器会在 ClickHouse 起来之前就去建表、连不上退出。
// Station 不能有启动探针：没过之前后面的都不起，它出一点问题就会挡住存储。
// 采集器是主容器：停的时候它先停、把手里的写完，ClickHouse 才停
func TestStation_ContainersInOrder(t *testing.T) {
	for name, want := range map[string]struct {
		before []string // 写在主容器之前的
		main   string
	}{
		"full":                {[]string{"render-collector-config", "station", "check-clickhouse-cpu", "clickhouse"}, "collector"},
		"existing-secret":     {[]string{"render-collector-config", "station", "check-clickhouse-cpu", "clickhouse"}, "collector"},
		"external-clickhouse": {[]string{"render-collector-config", "station"}, "collector"},
		"exposed":             {[]string{"render-collector-config", "station", "check-clickhouse-cpu", "clickhouse"}, "collector"},
		"lean":                {nil, "station"},
	} {
		spec := stationOf(t, mustRender(t, variants(t)[name])).Spec.Template.Spec
		if got := containerNames(spec.InitContainers); !slices.Equal(got, want.before) {
			t.Errorf("%s：主容器之前的是 %v，want %v", name, got, want.before)
		}
		if got := containerNames(spec.Containers); !slices.Equal(got, []string{want.main}) {
			t.Errorf("%s：主容器是 %v，want %s", name, got, want.main)
		}
		for _, c := range spec.InitContainers {
			if isSidecar(c) != (c.Name == "station" || c.Name == "clickhouse") {
				t.Errorf("%s：%s 是不是 sidecar 不对", name, c.Name)
			}
			if (c.StartupProbe != nil) != (c.Name == "clickhouse") {
				t.Errorf("%s：%s 有没有启动探针不对", name, c.Name)
			}
		}
		for _, c := range spec.Containers {
			if c.RestartPolicy != nil {
				t.Errorf("%s：主容器 %s 不能写 restartPolicy，K8s 会拒绝", name, c.Name)
			}
		}
	}
}

// 建好之后不能改的字段（选择器、卷的模板、起停次序……）在哪一种装法下都一样：
// 不一样时，装好的人开关一次遥测或换一次 ClickHouse，helm upgrade 就被 K8s 拒绝
func TestStation_SwitchingOptionsCanUpgrade(t *testing.T) {
	fixed := func(name string) appsv1.StatefulSetSpec {
		spec := stationOf(t, mustRender(t, variants(t)[name])).Spec
		// K8s 只准改这几项（apps/v1 StatefulSet 的更新校验）
		spec.Replicas, spec.Template, spec.UpdateStrategy = nil, corev1.PodTemplateSpec{}, appsv1.StatefulSetUpdateStrategy{}
		spec.PersistentVolumeClaimRetentionPolicy, spec.MinReadySeconds, spec.Ordinals = nil, 0, nil
		return spec
	}
	want := fixed("full")
	for name := range variants(t) {
		if got := fixed(name); !reflect.DeepEqual(got, want) {
			t.Errorf("%s 与 full 有改不了的字段不同：\n%+v\n%+v", name, got, want)
		}
	}
	// 默认的 OrderedReady 有个坑：写错的配置让 Pod 起不来之后，改对了它也不换掉坏的那个，要人去删（K8s 文档的 Forced rollback 一节）
	if want.PodManagementPolicy != appsv1.ParallelPodManagement {
		t.Errorf("podManagementPolicy = %q，应当是 Parallel", want.PodManagementPolicy)
	}
}

// 写到哪就从哪读；中间那个目录是同一个卷，采集器那边只读
func TestCollector_ReadsGeneratedConfig(t *testing.T) {
	const component = "station"
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	t.Helper()
	generate, collector := containerOf(t, ms, component, "render-collector-config"), containerOf(t, ms, component, "collector")
	if len(generate.Args) != 3 || !slices.Equal(generate.Args[:2], []string{"render-collector-config", "--output"}) {
		t.Fatalf("生成配置的命令不对：%v", generate.Args)
	}
	path := generate.Args[2]
	if !slices.Equal(collector.Args, []string{"--config=" + path}) {
		t.Errorf("写到 %s，采集器读的是 %v", path, collector.Args)
	}
	for _, c := range []corev1.Container{generate, collector} {
		if !slices.ContainsFunc(c.VolumeMounts, func(m corev1.VolumeMount) bool {
			return m.Name == "collector-config" && strings.HasPrefix(path, m.MountPath+"/") && m.ReadOnly == (c.Name == "collector")
		}) {
			t.Errorf("%s 没有按要求挂上放配置的卷：%+v", c.Name, c.VolumeMounts)
		}
	}
	if own := containerOf(t, ms, "station", "collector"); own.Image != collector.Image {
		t.Errorf("两处采集器要是同一个版本：%s、%s", own.Image, collector.Image)
	}
	if station := containerOf(t, ms, "station", "station"); station.Image != generate.Image {
		t.Errorf("生成配置用的要是 Station 自己的镜像 %s：%s", station.Image, generate.Image)
	}
}

// ClickHouse 没有密码，靠只听本机挡住外面：没有 Service，镜像自带的「听全部地址」那份配置被盖掉，别处也没有写监听地址；
// 探针从容器里面查（从外面连不到）
func TestStation_ClickHouseOnlyListensLocally(t *testing.T) {
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	for _, m := range ms {
		if s, ok := m.object.(*corev1.Service); ok {
			for _, p := range s.Spec.Ports {
				if p.Port == 8123 || p.Port == 9000 {
					t.Errorf("Service %s 开了 ClickHouse 的端口", m.name)
				}
			}
		}
	}
	clickhouse := containerOf(t, ms, "station", "clickhouse")
	files := map[string]string{} // 挂到哪 → 内容
	config := get[*corev1.ConfigMap](t, ms, "ConfigMap", releaseName+"-clickhouse")
	for _, m := range clickhouse.VolumeMounts {
		if m.SubPath != "" {
			files[m.MountPath] = config.Data[m.SubPath]
		}
	}
	const imageDefault = "/etc/clickhouse-server/config.d/docker_related_config.xml"
	listening := 0
	for path, content := range files {
		listening += strings.Count(content, "<listen_host>")
		if path == imageDefault && !strings.Contains(content, "<listen_host>127.0.0.1</listen_host>") {
			t.Errorf("%s 要写成只听本机：%s", path, content)
		}
	}
	if files[imageDefault] == "" || listening != 1 {
		t.Errorf("镜像自带的 %s 要被盖掉，监听地址只写一处（现在 %d 处）", imageDefault, listening)
	}
	for name, probe := range map[string]*corev1.Probe{"启动": clickhouse.StartupProbe, "存活": clickhouse.LivenessProbe, "就绪": clickhouse.ReadinessProbe} {
		if probe == nil || probe.Exec == nil || !strings.Contains(strings.Join(probe.Exec.Command, " "), "http://127.0.0.1:8123/ping") {
			t.Errorf("%s探针要在容器里面查：%+v", name, probe)
		}
	}
	for _, e := range clickhouse.Env {
		t.Errorf("不该有环境变量 %s：镜像的启动脚本会据它改账号", e.Name)
	}
}

// 数据卷：一直是同一个名字，卸载时留下；给了现成的就用现成的，不再建。不装遥测或用外接的 ClickHouse 时没有
func TestStation_DataVolume(t *testing.T) {
	const own = releaseName + "-station-data"
	for name, want := range map[string]string{"full": own, "exposed": "old-data", "external-clickhouse": "", "lean": ""} {
		ms := mustRender(t, variants(t)[name])
		mounted := ""
		for _, v := range stationOf(t, ms).Spec.Template.Spec.Volumes {
			if v.PersistentVolumeClaim != nil {
				mounted = v.PersistentVolumeClaim.ClaimName
			}
		}
		if mounted != want {
			t.Errorf("%s 挂的卷是 %q，want %q", name, mounted, want)
		}
		if built := ms.find("PersistentVolumeClaim", own) != nil; built != (want == own) {
			t.Errorf("%s：建了自己的卷 = %v", name, built)
		}
	}
	claim := get[*corev1.PersistentVolumeClaim](t, mustRender(t, render{cluster: newFakeCluster(t), set: []string{"persistence.storageClass=fast", "station.clickhouse.persistence.size=50Gi"}}), "PersistentVolumeClaim", own)
	if claim.Annotations["helm.sh/resource-policy"] != "keep" {
		t.Error("卸载时要留下")
	}
	if claim.Spec.Resources.Requests.Storage().String() != "50Gi" || *claim.Spec.StorageClassName != "fast" {
		t.Errorf("大小与存储类没有用设置的：%+v", claim.Spec)
	}
}

// 应用发数据的地址不看 Station 自己就没就绪：它没就绪时采集器是能收的。停的时候留够时间把手里的数据写完
func TestStation_ReceivesWhileNotReady(t *testing.T) {
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	if !get[*corev1.Service](t, ms, "Service", releaseName+"-otel-collector").Spec.PublishNotReadyAddresses {
		t.Error("没就绪的 Pod 也要留在 Service 里")
	}
	if grace := stationOf(t, ms).Spec.Template.Spec.TerminationGracePeriodSeconds; grace == nil || *grace < 60 {
		t.Errorf("四个容器共用这段停止时间，默认的 30 秒不够：%v", grace)
	}
	// Agent 攒得住，要等采集器的几路都准备好了才送：早送的认不出是哪个 Pod
	if get[*corev1.Service](t, ms, "Service", releaseName+"-station").Spec.PublishNotReadyAddresses {
		t.Error("Agent 往 Station 送的那个地址，没就绪也接着送")
	}
}

// 内存里的数据由 ClickHouse 自己的停前钩子写到盘上：它只等采集器退出，不等别的容器的钩子。外接的 ClickHouse 没有这个容器，谁也不用等
func TestStation_ClickhouseWritesDownBeforeItStops(t *testing.T) {
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	script := get[*corev1.ConfigMap](t, ms, "ConfigMap", releaseName+"-clickhouse").Data["before-stop.sh"]
	file, err := os.ReadFile("../atlhyper/files/clickhouse-before-stop.sh")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(script) != strings.TrimSpace(string(file)) {
		t.Errorf("放进去的脚本不是那一份：\n%s", script)
	}
	for _, c := range longRunning(stationOf(t, ms).Spec.Template.Spec) {
		if c.Name != "clickhouse" {
			if c.Lifecycle != nil {
				t.Errorf("%s 也有钩子：ClickHouse 不等它", c.Name)
			}
			continue
		}
		if c.Lifecycle == nil || c.Lifecycle.PreStop == nil || c.Lifecycle.PreStop.Exec == nil {
			t.Fatal("ClickHouse 停之前没有写到盘上")
		}
		at := c.Lifecycle.PreStop.Exec.Command[len(c.Lifecycle.PreStop.Exec.Command)-1]
		if !slices.ContainsFunc(c.VolumeMounts, func(m corev1.VolumeMount) bool { return m.MountPath == at && m.SubPath == "before-stop.sh" }) {
			t.Errorf("%s 没有挂进来", at)
		}
	}
}
