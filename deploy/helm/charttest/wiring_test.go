package charttest

import (
	"slices"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// podTemplate 对象里的 Pod 模板；不是工作负载时为 nil
func podTemplate(object runtime.Object) *corev1.PodTemplateSpec {
	switch o := object.(type) {
	case *appsv1.Deployment:
		return &o.Spec.Template
	case *appsv1.StatefulSet:
		return &o.Spec.Template
	case *appsv1.DaemonSet:
		return &o.Spec.Template
	}
	return nil
}

func selectorOf(object runtime.Object) *metav1.LabelSelector {
	switch o := object.(type) {
	case *appsv1.Deployment:
		return o.Spec.Selector
	case *appsv1.StatefulSet:
		return o.Spec.Selector
	case *appsv1.DaemonSet:
		return o.Spec.Selector
	}
	return nil
}

func allContainers(spec corev1.PodSpec) []corev1.Container {
	return append(append([]corev1.Container{}, spec.InitContainers...), spec.Containers...)
}

// secretRefs 工作负载的环境变量引用了哪些密钥
func secretRefs(object runtime.Object) []corev1.SecretKeySelector {
	template := podTemplate(object)
	if template == nil {
		return nil
	}
	var refs []corev1.SecretKeySelector
	for _, c := range allContainers(template.Spec) {
		for _, env := range c.Env {
			if env.ValueFrom != nil && env.ValueFrom.SecretKeyRef != nil {
				refs = append(refs, *env.ValueFrom.SecretKeyRef)
			}
		}
	}
	return refs
}

// variants 几种装法；每一种都要能通过下面的核对
func variants(t *testing.T) map[string]render {
	return map[string]render{
		"full":            {cluster: newFakeCluster(t)},
		"lean":            {cluster: newFakeCluster(t), set: []string{"telemetry.enabled=false"}},
		"existing-secret": {set: []string{"secrets.existingSecret=my-secret"}},
		"external-clickhouse": {cluster: newFakeCluster(t), set: []string{"station.clickhouse.enabled=false",
			"station.clickhouse.externalEndpoint=clickhouse.example.com:9000", "station.clickhouse.externalUsername=shop", "station.clickhouse.externalPassword=placeholder1"}},
		"no-node-exporter": {cluster: newFakeCluster(t), set: []string{"agent.nodeExporter.enabled=false"}},
		"container-logs":   {cluster: newFakeCluster(t), set: []string{"agent.containerLogs.namespaces={shop,billing}"}},
		"exposed": {cluster: newFakeCluster(t), values: `
master:
  publicURL: https://atlhyper.example.com
  extraEnv: [{ name: MASTER_LOG_LEVEL, value: debug }]
  extraVolumes: [{ name: github-key, secret: { secretName: github-key } }]
  extraVolumeMounts: [{ name: github-key, mountPath: /app/secrets, readOnly: true }]
station:
  rbac: { readOnly: true }
  extraEnv: [{ name: AGENT_LOG_LEVEL, value: debug }]
  nodeSelector: { disk: ssd }
  tolerations: [{ operator: Exists }]
  collector: { scrape: { ciliumEnvoy: true } }
  clickhouse: { persistence: { existingClaim: old-data } }
agent:
  nodeExporter: { enabled: false, existingAddress: "$(NODE_IP):9100" }
  kubelet: { enabled: false }
persistence: { storageClass: fast }
imagePullSecrets: [{ name: registry }]
ingress: { enabled: true, className: nginx, host: atlhyper.example.com, tlsSecret: atlhyper-tls, annotations: { example.com/a: b } }
gateway: { enabled: true, parentRefs: [{ name: public, namespace: gateways }], hostnames: [atlhyper.example.com] }
`},
	}
}

func eachVariant(t *testing.T, check func(t *testing.T, ms manifests)) {
	for name, r := range variants(t) {
		t.Run(name, func(t *testing.T) { check(t, mustRender(t, r)) })
	}
}

// 引用的东西都在：密钥的键、卷、配置文件、账号、集群角色
func TestWiring_ReferencesExist(t *testing.T) {
	eachVariant(t, func(t *testing.T, ms manifests) {
		for _, m := range ms {
			template := podTemplate(m.object)
			if template == nil {
				continue
			}
			for _, ref := range secretRefs(m.object) {
				if secret, ok := ms.find("Secret", ref.Name).(*corev1.Secret); ok && len(secret.Data[ref.Key]) == 0 || !ok && !slices.Contains(secretKeys, ref.Key) {
					t.Errorf("%s 引用了 Secret 里没有的 %s", m.name, ref.Key)
				}
			}
			if sa := template.Spec.ServiceAccountName; sa != "" && ms.find("ServiceAccount", sa) == nil {
				t.Errorf("%s 用的账号 %s 没有建", m.name, sa)
			}
			checkVolumes(t, ms, m, template.Spec)
		}
		for _, m := range ms {
			if b, ok := m.object.(*rbacv1.ClusterRoleBinding); ok {
				if ms.find("ClusterRole", b.RoleRef.Name) == nil {
					t.Errorf("%s 绑的角色 %s 没有建", m.name, b.RoleRef.Name)
				}
				for _, s := range b.Subjects {
					if s.Namespace != releaseNS || ms.find("ServiceAccount", s.Name) == nil {
						t.Errorf("%s 绑的账号 %s/%s 没有建", m.name, s.Namespace, s.Name)
					}
				}
			}
		}
	})
}

func checkVolumes(t *testing.T, ms manifests, m manifest, spec corev1.PodSpec) {
	t.Helper()
	configKeys := map[string]map[string]string{}
	have := map[string]bool{}
	for _, v := range spec.Volumes {
		have[v.Name] = true
		if v.ConfigMap != nil {
			configKeys[v.Name] = get[*corev1.ConfigMap](t, ms, "ConfigMap", v.ConfigMap.Name).Data
		}
		if pvc := v.PersistentVolumeClaim; pvc != nil && pvc.ClaimName != "old-data" && ms.find("PersistentVolumeClaim", pvc.ClaimName) == nil {
			t.Errorf("%s 用的卷 %s 没有建", m.name, pvc.ClaimName)
		}
	}
	for _, c := range allContainers(spec) {
		for _, mount := range c.VolumeMounts {
			if !have[mount.Name] {
				t.Errorf("%s 挂的 %s 没有声明", m.name, mount.Name)
			}
			if data, ok := configKeys[mount.Name]; ok && mount.SubPath != "" && data[mount.SubPath] == "" {
				t.Errorf("%s 挂的配置文件 %s 不存在", m.name, mount.SubPath)
			}
		}
	}
}

// 每个 Service 正好选中一个工作负载，目标端口在它的容器上；工作负载的选择器选得中自己的 Pod
func TestWiring_ServicesReachTheirPods(t *testing.T) {
	eachVariant(t, func(t *testing.T, ms manifests) {
		services := 0
		for _, m := range ms {
			if selector := selectorOf(m.object); selector != nil {
				s, err := metav1.LabelSelectorAsSelector(selector)
				if err != nil || !s.Matches(labels.Set(podTemplate(m.object).Labels)) {
					t.Errorf("%s 的选择器选不中自己的 Pod：%v", m.name, err)
				}
			}
			service, ok := m.object.(*corev1.Service)
			if !ok {
				continue
			}
			services++
			var hit []manifest
			for _, w := range ms {
				if template := podTemplate(w.object); template != nil && labels.SelectorFromSet(service.Spec.Selector).Matches(labels.Set(template.Labels)) {
					hit = append(hit, w)
				}
			}
			if len(hit) != 1 {
				t.Errorf("Service %s 应当正好选中一个工作负载，实际 %d 个", m.name, len(hit))
				continue
			}
			for _, port := range service.Spec.Ports {
				if !hasPort(podTemplate(hit[0].object).Spec, port.TargetPort) {
					t.Errorf("Service %s 的目标端口 %s 不在 %s 的容器上", m.name, port.TargetPort.String(), hit[0].name)
				}
			}
		}
		if services < 1 {
			t.Fatalf("只看到 %d 个 Service", services)
		}
	})
}

// hasPort 目标端口在不在 Pod 上。写名字的只认主容器：sidecar 的端口名不是每个版本的 K8s 都找得到，要写数字
func hasPort(spec corev1.PodSpec, target intstr.IntOrString) bool {
	if target.Type == intstr.String {
		return slices.ContainsFunc(spec.Containers, func(c corev1.Container) bool {
			return slices.ContainsFunc(c.Ports, func(p corev1.ContainerPort) bool { return p.Name == target.StrVal })
		})
	}
	return slices.ContainsFunc(longRunning(spec), func(c corev1.Container) bool {
		return slices.ContainsFunc(c.Ports, func(p corev1.ContainerPort) bool { return p.ContainerPort == target.IntVal })
	})
}

// 互相访问的地址：主控与采集器的指向建出来的 Service 与它开的端口，且跟着安装名与命名空间走；同一个 Pod 里的走本机
func TestWiring_InternalAddresses(t *testing.T) {
	ms := mustRender(t, render{release: "shop-ops", namespace: releaseNS, set: []string{"secrets.existingSecret=s"}})
	const prefix = "shop-ops-atlhyper"
	env := map[string][]string{} // 容器 → 变量=值
	for _, m := range ms {
		if template := podTemplate(m.object); template != nil {
			for _, c := range allContainers(template.Spec) {
				for _, e := range c.Env {
					env[c.Name] = append(env[c.Name], e.Name+"="+e.Value)
				}
			}
		}
	}
	for _, want := range []struct{ container, variable string }{
		{"controller", "OTEL_EXPORTER_OTLP_ENDPOINT=http://" + prefix + "-otel-collector." + releaseNS + ".svc:4317"},
		{"controller", "OTEL_SERVICE_NAME=" + prefix + "-controller"},
		{"station", "AGENT_MASTER_URL=http://" + prefix + "-controller:8081"},
		{"station", "OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4317"},
		{"station", "AGENT_CLICKHOUSE_ENDPOINT=clickhouse://127.0.0.1:9000"},
		{"render-collector-config", "AGENT_CLICKHOUSE_ENDPOINT=clickhouse://127.0.0.1:9000"},
		{"render-collector-config", "AGENT_STATION_URL=http://" + prefix + "-otel-collector." + releaseNS + ".svc:4318"},
	} {
		if !slices.Contains(env[want.container], want.variable) {
			t.Errorf("%s 没有 %s：%v", want.container, want.variable, env[want.container])
		}
	}
	for service, ports := range map[string][]int32{"-controller": {8080, 8081}, "-otel-collector": {4317, 4318}} {
		var open []int32
		for _, p := range get[*corev1.Service](t, ms, "Service", prefix+service).Spec.Ports {
			open = append(open, p.Port)
		}
		if !slices.Equal(open, ports) {
			t.Errorf("%s 开的端口是 %v，want %v", service, open, ports)
		}
	}
}

// 装两份不撞：不同命名空间同名、同一命名空间不同名都行（没有命名空间的对象名里带着命名空间与安装名）
func TestNames_TwoInstallsDoNotCollide(t *testing.T) {
	secret := []string{"secrets.existingSecret=s"}
	installs := []render{{set: secret}, {namespace: "other", set: secret}, {release: "atlhyper-two", set: secret}}
	seen := map[string]int{}
	for i, r := range installs {
		for _, m := range mustRender(t, r) {
			if clusterScoped := strings.HasPrefix(m.kind, "ClusterRole"); clusterScoped != (m.namespace == "") {
				t.Errorf("%s/%s 的命名空间写得不对：%q", m.kind, m.name, m.namespace)
			}
			id := m.kind + " " + m.namespace + "/" + m.name
			if first, dup := seen[id]; dup {
				t.Errorf("第 %d 份与第 %d 份都有 %s", i+1, first+1, id)
			}
			seen[id] = i
		}
	}
}

// 安装名很长时对象名仍然合法：Service 与标签最长 63 个字符；StatefulSet 的名字还要加上修订号当标签（加 11 个字符）
func TestNames_LongReleaseName(t *testing.T) {
	ms := mustRender(t, render{release: "a-very-long-release-name-that-goes-on-and-on-forever", set: []string{"secrets.existingSecret=s"}})
	for _, m := range ms {
		limit := 63
		if m.kind == "StatefulSet" {
			limit -= len("-0123456789")
		}
		if m.namespace != "" && len(m.name) > limit {
			t.Errorf("%s/%s 有 %d 个字符，最多 %d", m.kind, m.name, len(m.name), limit)
		}
	}
}

// 默认不对外开口子：Service 都只在集群内，没有 Ingress / HTTPRoute；Station 只开接收应用数据的两个端口；
// 主控给网页与接口的端口从哪都能连（入口在哪各集群不一样），收上报的端口只让 Station 连
func TestDefaults_NothingExposed(t *testing.T) {
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	for _, m := range ms {
		if m.kind == "Ingress" || m.kind == "HTTPRoute" {
			t.Errorf("默认不该有 %s", m.kind)
		}
		if s, ok := m.object.(*corev1.Service); ok && s.Spec.Type != corev1.ServiceTypeClusterIP {
			t.Errorf("Service %s 是 %s", m.name, s.Spec.Type)
		}
	}
	station := get[*networkingv1.NetworkPolicy](t, ms, "NetworkPolicy", releaseName+"-station")
	var open []int32
	for _, rule := range station.Spec.Ingress {
		for _, p := range rule.Ports {
			open = append(open, p.Port.IntVal)
		}
		if len(rule.Ports) == 0 {
			t.Error("没写端口等于全部放行")
		}
	}
	if !slices.Equal(open, []int32{4317, 4318}) || !slices.Equal(station.Spec.PolicyTypes, []networkingv1.PolicyType{networkingv1.PolicyTypeIngress}) {
		t.Errorf("Station 只该开 4317、4318：%v", open)
	}
	controller := get[*networkingv1.NetworkPolicy](t, ms, "NetworkPolicy", releaseName+"-controller")
	want := map[int32]string{8080: "", 8081: "station"} // 空 = 不限来源
	for _, rule := range controller.Spec.Ingress {
		if len(rule.From) > 1 || len(rule.Ports) != 1 {
			t.Fatalf("主控的规则应当一个端口、最多一个来源：%+v", rule)
		}
		from := ""
		if len(rule.From) == 1 {
			from = rule.From[0].PodSelector.MatchLabels["app.kubernetes.io/component"]
		}
		if port := rule.Ports[0].Port.IntVal; from != want[port] {
			t.Errorf("主控的 %d 端口让 %q 连", port, from)
		}
	}
	if len(controller.Spec.Ingress) != len(want) {
		t.Errorf("主控应当正好有 %d 条规则", len(want))
	}
}

// usesToken 要带着账号的令牌去访问 K8s 的容器：Station 里的读 API Server，Agent 里的读本机的 kubelet（不采 kubelet 时没有）
func usesToken(ms manifests, m manifest, container string) bool {
	switch m.name {
	case releaseName + "-station":
		return container == "station" || container == "collector"
	case releaseName + "-agent":
		return container == "collector" && ms.find("ServiceAccount", m.name) != nil
	}
	return false
}

// getsToken 容器里有没有账号的令牌：自己挂了一份；或者 Pod 没关自动挂载，容器也没有用别的卷占住那个目录（占住了 K8s 就不再挂）
func getsToken(pod corev1.PodSpec, c corev1.Container) bool {
	for _, m := range c.VolumeMounts {
		if m.MountPath != tokenDir {
			continue
		}
		i := slices.IndexFunc(pod.Volumes, func(v corev1.Volume) bool { return v.Name == m.Name })
		return pod.Volumes[i].Projected != nil
	}
	return pod.AutomountServiceAccountToken == nil || *pod.AutomountServiceAccountToken
}

// 每个容器都不用 root、不要特权、根文件系统只读；只有写得出理由的例外
func TestDefaults_ContainerSecurity(t *testing.T) {
	writableRoot := map[string]string{"clickhouse": "镜像的启动脚本写 users.d"}
	asRoot := map[string]string{"log-position-dir": "改节点上那个目录的权限，做完就退出"}
	eachVariant(t, func(t *testing.T, ms manifests) {
		for _, m := range ms {
			template := podTemplate(m.object)
			if template == nil {
				continue
			}
			pod := template.Spec.SecurityContext
			if pod == nil || pod.RunAsNonRoot == nil || !*pod.RunAsNonRoot || pod.SeccompProfile == nil {
				t.Errorf("%s 应当不用 root 跑、带 seccomp", m.name)
			}
			for _, c := range allContainers(template.Spec) {
				if user, _ := runsAs(template.Spec, c); user < 0 || (user == 0) != (asRoot[c.Name] != "") {
					t.Errorf("%s/%s 应当写明用哪个用户，且不是 root：%d", m.name, c.Name, user)
				}
				if uses := usesToken(ms, m, c.Name); getsToken(template.Spec, c) != uses {
					t.Errorf("%s/%s 要用令牌 = %v，令牌挂了 = %v", m.name, c.Name, uses, !uses)
				}
				sc := c.SecurityContext
				if sc == nil || sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation || sc.Capabilities == nil || !slices.Equal(sc.Capabilities.Drop, []corev1.Capability{"ALL"}) {
					t.Errorf("%s/%s 应当去掉全部特权", m.name, c.Name)
					continue
				}
				if readOnly := sc.ReadOnlyRootFilesystem != nil && *sc.ReadOnlyRootFilesystem; readOnly == (writableRoot[c.Name] != "") {
					t.Errorf("%s/%s 的根文件系统只读 = %v", m.name, c.Name, readOnly)
				}
				if c.Resources.Requests.Memory().IsZero() || c.Resources.Limits.Memory().IsZero() {
					t.Errorf("%s/%s 没有内存申请或上限", m.name, c.Name)
				}
				if tag := c.Image[strings.LastIndex(c.Image, ":")+1:]; tag == "latest" || strings.Contains(tag, "/") {
					t.Errorf("%s 的镜像没有钉版本", c.Image)
				}
			}
		}
	})
}

// 打开网页的入口指到主控：网页与接口是同一个端口
func TestWiring_WebEntries(t *testing.T) {
	ms := mustRender(t, variants(t)["exposed"])
	ingress := get[*networkingv1.Ingress](t, ms, "Ingress", releaseName+"-web")
	backend := ingress.Spec.Rules[0].HTTP.Paths[0].Backend.Service
	service := get[*corev1.Service](t, ms, "Service", backend.Name)
	if i := slices.IndexFunc(service.Spec.Ports, func(p corev1.ServicePort) bool { return p.Name == backend.Port.Name }); i < 0 || service.Spec.Ports[i].Port != 8080 {
		t.Errorf("Ingress 指到 %s 的 %s 端口：%+v", backend.Name, backend.Port.Name, service.Spec.Ports)
	}
	i := slices.IndexFunc(ms, func(m manifest) bool { return m.kind == "HTTPRoute" && m.name == releaseName+"-web" })
	if i < 0 {
		t.Fatal("没有 HTTPRoute")
	}
	text := goldenText(ms[i])
	if !strings.Contains(text, "- name: "+releaseName+"-controller\n          port: 8080") {
		t.Errorf("HTTPRoute 没有指到主控的 8080：\n%s", text)
	}
}

// 主控换版时要先停旧的再起新的：起来之后一秒内就开始接请求，不等固定的几秒
func TestWiring_MasterServesSoonAfterStart(t *testing.T) {
	c := containerOf(t, mustRender(t, render{set: []string{"secrets.existingSecret=s"}}), "controller", "controller")
	if c.StartupProbe == nil || c.StartupProbe.PeriodSeconds != 1 || c.StartupProbe.InitialDelaySeconds != 0 || c.ReadinessProbe.InitialDelaySeconds != 0 {
		t.Errorf("启动探针 %+v，就绪探针 %+v", c.StartupProbe, c.ReadinessProbe)
	}
}
