package charttest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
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
		{"已有的 node-exporter 只给了名字", render{set: []string{"agent.nodeExporter.enabled=false", "agent.nodeExporter.existingService.name=ne", secret}}, "both name and namespace"},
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

// 只给集群 ID 就能装：三个镜像都用安装包写着的正式版本，不退回 latest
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
	for _, component := range []string{"controller", "web", "agent"} {
		want := "ghcr.io/bukahou/atlhyper-" + component + ":" + string(found[1])
		if got := get[*appsv1.Deployment](t, ms, "Deployment", releaseName+"-"+component).Spec.Template.Spec.Containers[0].Image; got != want {
			t.Errorf("%s 的镜像是 %s，want %s", component, got, want)
		}
	}
}

// 不用正式版本时（开发版只构建改到的组件），三个镜像的标签可以不同：组件自己的标签优先
func TestValues_ImageTagPerComponent(t *testing.T) {
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=s", "station.imageTag=v1.0.0-def5678"}})
	for component, want := range map[string]string{
		"controller": "ghcr.io/bukahou/atlhyper-controller:v1.0.0-abc1234",
		"web":        "ghcr.io/bukahou/atlhyper-web:v1.0.0-abc1234",
		"agent":      "ghcr.io/bukahou/atlhyper-agent:v1.0.0-def5678",
	} {
		if got := get[*appsv1.Deployment](t, ms, "Deployment", releaseName+"-"+component).Spec.Template.Spec.Containers[0].Image; got != want {
			t.Errorf("%s 的镜像是 %s，want %s", component, got, want)
		}
	}
}

// 镜像自己搬到别的仓库的：三个组件都从那里拉
func TestValues_OwnRegistry(t *testing.T) {
	ms := mustRender(t, render{set: []string{"secrets.existingSecret=own", "image.registry=registry.example.com:5000", "image.repository=mirror/atlhyper"}})
	for _, component := range []string{"controller", "web", "agent"} {
		got := get[*appsv1.Deployment](t, ms, "Deployment", "atlhyper-"+component).Spec.Template.Spec.Containers[0].Image
		if want := "registry.example.com:5000/mirror/atlhyper-" + component + ":v1.0.0-abc1234"; got != want {
			t.Errorf("%s 的镜像 = %s，期望 %s", component, got, want)
		}
	}
}
