package charttest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// 写错、写漏、组合不成立的设置在渲染时失败，说清是哪一项
func TestValues_Rejected(t *testing.T) {
	secret := "secrets.existingSecret=s"
	tests := []struct {
		name    string
		r       render
		wantErr string
	}{
		{"没给集群 ID", render{bare: true, set: []string{"image.tag=v1", secret}}, "clusterId is required"},
		{"集群 ID 不合规", render{set: []string{"clusterId=Shop_1", secret}}, "/clusterId"},
		{"键名写错", render{set: []string{"station.clickhouse.persistance.size=5Gi", secret}}, "persistance"},
		{"给对象另起名字（数据卷也叫这个名字，改一次就换成一个空的库）", render{set: []string{"fullnameOverride=other", secret}}, "fullnameOverride"},
		{"关了 ClickHouse 又没给外接地址", render{set: []string{"station.clickhouse.enabled=false", secret}}, "externalEndpoint"},
		{"外接地址带了协议", render{set: []string{"station.clickhouse.enabled=false", "station.clickhouse.externalEndpoint=tcp://ch:9000", secret}}, "externalEndpoint"},
		{"自带与外接都给了", render{set: []string{"station.clickhouse.externalEndpoint=ch:9000", secret}}, "station.clickhouse.enabled is true"},
		{"外接 ClickHouse 没给密码（否则拿随机生成的去连）", render{cluster: newFakeCluster(t), set: []string{"station.clickhouse.enabled=false", "station.clickhouse.externalEndpoint=ch:9000"}}, "station.clickhouse.externalPassword is required"},
		{"升级时改成外接、没给密码", render{cluster: newFakeCluster(t).withSecret(secretName, existingSecretData()), upgrade: true,
			set: []string{"station.clickhouse.enabled=false", "station.clickhouse.externalEndpoint=ch:9000"}}, "station.clickhouse.externalPassword is required"},
		{"外接 ClickHouse 的密码里有要转义的字符（会拼进连接地址）", render{set: []string{"station.clickhouse.enabled=false", "station.clickhouse.externalEndpoint=ch:9000", "station.clickhouse.externalPassword=pla/ceholder", secret}}, "externalPassword"},
		{"另加的 ClickHouse 设置少了最外面那一层（ClickHouse 起不来）", render{set: []string{"station.clickhouse.extraServerConfig=<text_log/>", secret}}, "station.clickhouse.extraServerConfig"},
		{"另加的 ClickHouse 用户设置少了最外面那一层", render{set: []string{"station.clickhouse.extraUsersConfig=max_threads: 4", secret}}, "station.clickhouse.extraUsersConfig"},
		{"外接的 ClickHouse 不归安装包配置", render{set: []string{"station.clickhouse.enabled=false", "station.clickhouse.externalEndpoint=ch:9000", "station.clickhouse.extraUsersConfig=<clickhouse/>", secret}}, "station.clickhouse.extraUsersConfig"},
		{"自带与已有的 node-exporter 都给了", render{set: []string{"agent.nodeExporter.existingAddress=127.0.0.1:9100", secret}}, "agent.nodeExporter.enabled is true"},
		{"已有的 node-exporter 没写端口", render{set: []string{"agent.nodeExporter.enabled=false", "agent.nodeExporter.existingAddress=127.0.0.1", secret}}, "existingAddress"},
		{"已有的 node-exporter 用了没有的变量", render{set: []string{"agent.nodeExporter.enabled=false", "agent.nodeExporter.existingAddress=$(HOST_IP):9100", secret}}, "existingAddress"},
		{"每台节点上那个采集器的内存上限用了少见的写法", render{set: []string{"agent.collector.resources.limits.memory=3e8", secret}}, "agent.collector.resources.limits.memory"},
		{"Agent 的端口要特权才能听", render{set: []string{"agent.ports.health=80", secret}}, "/agent/ports/health"},
		{"Agent 的端口没有这么大的", render{set: []string{"agent.ports.selfMetrics=65536", secret}}, "/agent/ports/selfMetrics"},
		{"Agent 的两个端口一样", render{set: []string{"agent.ports.health=19888", secret}}, "agent.ports.health and agent.ports.selfMetrics are both 19888"},
		{"Agent 的两个端口一样", render{set: []string{"agent.ports.selfMetrics=19133", secret}}, "agent.ports.health and agent.ports.selfMetrics are both 19133"},
		{"Agent 的端口与已有的 node-exporter 的一样", render{set: []string{"agent.nodeExporter.enabled=false", "agent.nodeExporter.existingAddress=$(NODE_IP):19133", secret}}, "agent.nodeExporter.existingAddress and agent.ports.health are both 19133"},
		{"收日志的命名空间不是合规的名字", render{set: []string{"agent.containerLogs.namespaces={Shop_1}", secret}}, "/agent/containerLogs/namespaces/0"},
		{"收日志的命名空间写了两次", render{set: []string{"agent.containerLogs.namespaces={shop,shop}", secret}}, "/agent/containerLogs/namespaces"},
		{"收自己的日志（采集器报的错又被收走，停不下来）", render{set: []string{"agent.containerLogs.namespaces={shop," + releaseNS + "}", secret}}, "cannot include " + releaseNS},
		{"采集器的内存上限用了少见的写法（算不出它自己该限多少）", render{set: []string{"station.collector.resources.limits.memory=3e9", secret}}, "station.collector.resources.limits.memory"},
		{"主库换成 mysql、没说连接地址在哪个 Secret 里", render{set: []string{"master.database.type=mysql", secret}}, "master.database.existingSecret is required"},
		{"给了主库的 Secret、主库却还是 sqlite", render{set: []string{"master.database.existingSecret=db", secret}}, "master.database.type is sqlite"},
		{"没有的主库种类", render{set: []string{"master.database.type=tidb", "master.database.existingSecret=db", secret}}, "/master/database/type"},
		{"连接地址直接写在设置里", render{set: []string{"master.database.type=mysql", "master.database.dsn=placeholder", secret}}, "dsn"},
		{"开了 Ingress 没给域名", render{set: []string{"ingress.enabled=true", secret}}, "ingress.host"},
		{"开了 Gateway 没给挂哪个", render{set: []string{"gateway.enabled=true", secret}}, "gateway.parentRefs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.r.run(t)
			if err == nil {
				t.Fatal("应当渲染失败")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("应当说明 %q：%v", tt.wantErr, err)
			}
		})
	}
}

// 只给集群 ID 就能装：两个镜像都用安装包写着的正式版本，不退回 latest
func TestValues_DefaultImageTagIsAppVersion(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(chartDir, "Chart.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`(?m)^appVersion: "(v\d+\.\d+\.\d+)"$`).FindSubmatch(raw)
	if found == nil {
		t.Fatal("Chart.yaml 的 appVersion 不是 v1.2.3 这种写法")
	}
	ms := mustRender(t, render{bare: true, set: []string{"clusterId=shop", "secrets.existingSecret=s"}})
	for _, component := range []string{"controller", "station"} {
		want := "ghcr.io/bukahou/atlhyper-" + component + ":" + string(found[1])
		if got := containerOf(t, ms, component, component).Image; got != want {
			t.Errorf("%s 的镜像是 %s，want %s", component, got, want)
		}
	}
}

// 接收与存储要先于 Station 起来，靠的是启动前容器一直开着的写法（restartPolicy: Always）：K8s 1.29 起默认认得。
// 更早的会不理这一项，Pod 停在第一个容器上等它结束，所以装的时候就拒绝
func TestValues_KubernetesVersion(t *testing.T) {
	ms := mustRender(t, variants(t)["full"])
	if !slices.ContainsFunc(stationOf(t, ms).Spec.Template.Spec.InitContainers, func(c corev1.Container) bool {
		return c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways
	}) {
		t.Fatal("没有用到这种写法了：Chart.yaml 的 kubeVersion 该跟着放宽")
	}
	for version, accepted := range map[string]bool{"v1.23.0": false, "v1.28.15": false, "v1.29.0": true, "v1.29.4+k3s1": true, "v1.31.2-gke.100": true} {
		_, err := render{set: []string{"secrets.existingSecret=s"}, kubeVersion: version}.run(t)
		if accepted && err != nil {
			t.Errorf("%s 该能装：%v", version, err)
		}
		if !accepted && (err == nil || !strings.Contains(err.Error(), "requires kubeVersion")) {
			t.Errorf("%s 该被拒绝并说出要的版本：%v", version, err)
		}
	}
}

// 不用正式版本时（开发版只构建改到的组件），两个镜像的标签可以不同：组件自己的标签优先
func TestValues_ImageTagPerComponent(t *testing.T) {
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=s", "station.imageTag=v1.0.0-def5678"}})
	for component, want := range map[string]string{
		"controller": "ghcr.io/bukahou/atlhyper-controller:v1.0.0-abc1234",
		"station":    "ghcr.io/bukahou/atlhyper-station:v1.0.0-def5678",
	} {
		if got := containerOf(t, ms, component, component).Image; got != want {
			t.Errorf("%s 的镜像是 %s，want %s", component, got, want)
		}
	}
}

// 镜像自己搬到别的仓库的：两个组件都从那里拉
func TestValues_OwnRegistry(t *testing.T) {
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=own", "image.registry=registry.example.com:5000", "image.repository=mirror/atlhyper"}})
	for _, component := range []string{"controller", "station"} {
		got := containerOf(t, ms, component, component).Image
		if want := "registry.example.com:5000/mirror/atlhyper-" + component + ":v1.0.0-abc1234"; got != want {
			t.Errorf("%s 的镜像 = %s，期望 %s", component, got, want)
		}
	}
}
