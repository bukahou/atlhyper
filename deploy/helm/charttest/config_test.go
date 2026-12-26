package charttest

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	agentconfig "AtlHyper/atlhyper_agent_v2/config"
	masterconfig "AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/model"
)

// envKeys 一个组件认得的环境变量（配置结构体的 env 标签）
func envKeys(t reflect.Type, out map[string]bool) map[string]bool {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if key, _, _ := strings.Cut(f.Tag.Get("env"), ","); key != "" {
			out[key] = true
		} else if f.Type.Kind() == reflect.Struct {
			envKeys(f.Type, out)
		}
	}
	return out
}

// containerEnv 一个容器的环境变量，密钥换成渲染出来的值，$(…) 按 K8s 的规则展开。用自己的 Secret 时密钥的值是「from-键」
func containerEnv(t *testing.T, ms manifests, component, name string) map[string]string {
	t.Helper()
	container := containerOf(t, ms, component, name)
	secret, _ := ms.find("Secret", secretName).(*corev1.Secret)
	env := map[string]string{}
	for _, e := range container.Env {
		value := e.Value
		switch {
		case e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil:
			value = "from-" + e.ValueFrom.SecretKeyRef.Key
			if secret != nil {
				value = string(secret.Data[e.ValueFrom.SecretKeyRef.Key])
			}
		case e.ValueFrom != nil && e.ValueFrom.FieldRef != nil:
			value = "from-" + e.ValueFrom.FieldRef.FieldPath
		case e.ValueFrom != nil && e.ValueFrom.ResourceFieldRef != nil:
			value = "from-" + e.ValueFrom.ResourceFieldRef.Resource
		}
		if _, dup := env[e.Name]; dup {
			t.Errorf("%s 的 %s 写了两遍", name, e.Name)
		}
		for earlier, v := range env { // K8s 只展开排在前面的
			value = strings.ReplaceAll(value, "$("+earlier+")", v)
		}
		if strings.Contains(value, "$(") {
			t.Errorf("%s 的 %s 引用了排在它后面、或没有的变量：%s", name, e.Name, value)
		}
		env[e.Name] = value
	}
	return env
}

// containerOf 一个工作负载里的一个容器（启动前的与 sidecar 也算）；没有就失败
func containerOf(t *testing.T, ms manifests, component, name string) corev1.Container {
	t.Helper()
	for _, m := range ms {
		template := podTemplate(m.object)
		if template == nil || m.name != releaseName+"-"+component {
			continue
		}
		for _, c := range allContainers(template.Spec) {
			if c.Name == name {
				return c
			}
		}
	}
	t.Fatalf("没有 %s 的容器 %s，渲染出来的是 %v", component, name, ms.ids())
	return corev1.Container{}
}

// loadWith 只带这些变量加载配置：开发机的终端会预先加载同名的变量，先清掉
func loadWith[C any](t *testing.T, known map[string]bool, env map[string]string, load func() (C, error)) C {
	t.Helper()
	for key := range known {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
	for key, value := range env {
		t.Setenv(key, value)
	}
	cfg, err := load()
	if err != nil {
		t.Fatalf("程序用这份配置起不来：%v", err)
	}
	return cfg
}

// 渲染出来的环境变量，两个程序都认、都能加载（必填的没有漏、格式都对），且两边的集群 ID 与令牌是同一份
func TestConfig_ProgramsAcceptRenderedEnv(t *testing.T) {
	master := envKeys(reflect.TypeFor[masterconfig.AppConfig](), map[string]bool{})
	station := envKeys(reflect.TypeFor[agentconfig.AppConfig](), map[string]bool{}) // Station 里跑的就是它，变量名也是它的
	station["CLICKHOUSE_PASSWORD"] = true                                           // 不给程序读，只用来拼 AGENT_CLICKHOUSE_ENDPOINT
	master["GOMEMLIMIT"], station["GOMEMLIMIT"] = true, true                        // Go 运行时自己读

	for _, name := range []string{"full", "lean", "external-clickhouse", "exposed"} {
		t.Run(name, func(t *testing.T) {
			ms := mustRender(t, variants(t)[name])
			masterEnv, stationEnv := containerEnv(t, ms, "controller", "controller"), containerEnv(t, ms, "station", "station")
			for component, c := range map[string]struct {
				env   map[string]string
				known map[string]bool
			}{"controller": {masterEnv, master}, "station": {stationEnv, station}} {
				for key := range c.env {
					if !c.known[key] {
						t.Errorf("%s 的 %s 程序不认", component, key)
					}
				}
			}

			m := loadWith(t, master, masterEnv, masterconfig.Load)
			a := loadWith(t, station, stationEnv, agentconfig.Load)
			if !m.Bootstrap.Enabled() || m.Bootstrap.ClusterID != a.Agent.ClusterID || m.Bootstrap.AgentToken != a.Master.Token {
				t.Error("主控首次登记的集群与令牌要与 Station 用的一样")
			}
			if err := model.ValidateClusterID(a.Agent.ClusterID); err != nil {
				t.Error(err)
			}
			if telemetry := name != "lean"; (a.ClickHouse.Endpoint != "") != telemetry || (a.Probe.OTLPEndpoint != "") != telemetry || (m.Telemetry.OTLPEndpoint != "") != telemetry {
				t.Errorf("有没有遥测 = %v，与 Station、主控拿到的地址对不上", telemetry)
			}
			// 各台机器上的 Agent 与 Station 同时装、一台一台换：一启动就核对会把还没送到的指标报成没有采
			if delay := a.ClickHouse.ContractCheckDelay; (delay >= 3*time.Minute) != (name != "lean") {
				t.Errorf("启动后 %s 就核对采到了没有", delay)
			}
			for component, env := range map[string]map[string]string{"controller": masterEnv, "station": stationEnv} {
				if env["POD_NAME"] != "from-metadata.name" || env["POD_NAMESPACE"] != "from-metadata.namespace" {
					t.Errorf("%s 要从 K8s 拿到自己的 Pod 名与命名空间", component)
				}
			}
		})
	}
}

// 集群 ID 的规则与主控的一致：主控认的安装包都收，主控不认的安装包也不收
func TestConfig_ClusterIDRuleMatches(t *testing.T) {
	for _, id := range []string{"a", "shop-1", "shop.tokyo", strings.Repeat("a", 63), strings.Repeat("a", 64), "Shop", "shop_1", "-shop", "shop-", ".shop", "商店"} {
		_, err := render{set: []string{"secrets.existingSecret=s", "clusterId=" + id}}.run(t)
		if (err == nil) != (model.ValidateClusterID(id) == nil) {
			t.Errorf("%q：安装包 %v，主控 %v", id, err, model.ValidateClusterID(id))
		}
	}
}

// web 只认 API_URL（atlhyper_web/src/config/backend.ts），安装包给的就是它
func TestConfig_WebEnv(t *testing.T) {
	source, err := os.ReadFile(filepath.Join(repoRoot, "atlhyper_web/src/config/backend.ts"))
	if err != nil {
		t.Fatal(err)
	}
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	for key := range containerEnv(t, ms, "web", "web") {
		if !strings.Contains(string(source), "process.env."+key) {
			t.Errorf("web 不认 %s", key)
		}
	}
}

// 数据卷挂在主控默认的库目录上：镜像的工作目录是 /app，默认库路径是相对它的
func TestConfig_ControllerVolumeHoldsDatabase(t *testing.T) {
	ms := mustRender(t, render{cluster: newFakeCluster(t)})
	container := get[*appsv1.Deployment](t, ms, "Deployment", releaseName+"-controller").Spec.Template.Spec.Containers[0]
	want := filepath.Join("/app", filepath.Dir(masterconfig.DefaultDBPath))
	if !slices.ContainsFunc(container.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == "data" && m.MountPath == want }) {
		t.Errorf("数据卷应当挂在 %s：%+v", want, container.VolumeMounts)
	}
}
