package charttest

import (
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
)

const tokenDir = "/var/run/secrets/kubernetes.io/serviceaccount"

// kubeletsReached 一份采集器配置会带着自己账号的令牌去连哪些 kubelet：地址，或「发现到的每台节点」
func kubeletsReached(c collectorConfig) (reached []string) {
	const everyNode = "发现到的每台节点"
	for id, receiver := range c.Receivers {
		text := fmt.Sprint(receiver)
		switch {
		case strings.HasPrefix(id, "receiver_creator") && strings.Contains(text, "auth_type:serviceAccount"):
			reached = append(reached, everyNode)
		case strings.HasPrefix(id, "kubeletstats"):
			reached = append(reached, fmt.Sprint(receiver["endpoint"]))
		case strings.HasPrefix(id, "prometheus"):
			for _, j := range receiver["config"].(map[string]any)["scrape_configs"].([]any) {
				job := j.(map[string]any)
				if job["authorization"] == nil {
					continue
				}
				if static, ok := job["static_configs"].([]any); ok && job["kubernetes_sd_configs"] == nil {
					reached = append(reached, fmt.Sprint(static[0].(map[string]any)["targets"].([]any)[0]))
				} else {
					reached = append(reached, everyNode)
				}
			}
		}
	}
	return reached
}

// 哪一种装法下，去连 kubelet 的采集器用的账号都只有那两项只读权限，读不到 Secret、改不了东西，而且只连自己那台节点的
func TestKubelet_TokenBelongsToTheSmallAccount(t *testing.T) {
	reachedSomewhere := false
	for name, r := range variants(t) {
		ms := mustRender(t, r)
		for _, kind := range []string{"StatefulSet station", "DaemonSet agent"} {
			kind, component, _ := strings.Cut(kind, " ")
			object := ms.find(kind, releaseName+"-"+component)
			if object == nil || name == "lean" {
				continue
			}
			c := collectorOf
			if component == "agent" {
				c = agentCollectorOf
			}
			reached := kubeletsReached(c(t, ms))
			if len(reached) == 0 {
				continue
			}
			reachedSomewhere = true
			for _, address := range reached {
				if host, port, err := net.SplitHostPort(address); err != nil || host != "from-status.hostIP" || port != "10250" {
					t.Errorf("%s：%s 连的是 %q，只该连自己那台节点的 kubelet", name, component, address)
				}
			}
			account := podTemplate(object).Spec.ServiceAccountName
			given := map[string]bool{}
			for _, m := range ms {
				if b, ok := m.object.(*rbacv1.ClusterRoleBinding); ok && slices.ContainsFunc(b.Subjects, func(s rbacv1.Subject) bool { return s.Name == account }) {
					maps.Copy(given, grants(get[*rbacv1.ClusterRole](t, ms, "ClusterRole", b.RoleRef.Name)))
				}
			}
			if got := slices.Sorted(maps.Keys(given)); !slices.Equal(got, []string{"/nodes/metrics get", "/nodes/stats get"}) {
				t.Errorf("%s：连 kubelet 的账号 %q 有 %v，只该有 nodes/stats 与 nodes/metrics 的 get", name, account, got)
			}
		}
	}
	if !reachedSomewhere {
		t.Error("没有一种装法去连 kubelet：上面的认法过时了")
	}
}

// 令牌只给采集器：Pod 不自动挂，采集器自己挂一份会定期换的，带着 CA（kubeletstats 没有它起不来）；别的容器一样都没有
func TestKubelet_OnlyCollectorHasTheToken(t *testing.T) {
	spec := agentOf(t, mustRender(t, render{cluster: newFakeCluster(t), set: []string{"agent.containerLogs.namespaces={shop}"}}))
	if spec.AutomountServiceAccountToken == nil || *spec.AutomountServiceAccountToken {
		t.Error("要关掉自动挂载，否则每个容器都有")
	}
	i := slices.IndexFunc(spec.Volumes, func(v corev1.Volume) bool { return v.Projected != nil })
	if i < 0 {
		t.Fatal("没有放令牌的卷")
	}
	var files []string
	for _, source := range spec.Volumes[i].Projected.Sources {
		switch {
		case source.ServiceAccountToken != nil && source.ServiceAccountToken.Audience == "": // kubelet 拿令牌去问 API Server，只认默认的受众
			files = append(files, source.ServiceAccountToken.Path)
		case source.ConfigMap != nil && source.ConfigMap.Name == "kube-root-ca.crt":
			files = append(files, source.ConfigMap.Items[0].Path)
		}
	}
	if !slices.Equal(files, []string{"token", "ca.crt"}) || len(spec.Volumes[i].Projected.Sources) != 2 {
		t.Errorf("卷里是 %v", files)
	}
	for _, c := range allContainers(spec) {
		mounted := slices.ContainsFunc(c.VolumeMounts, func(m corev1.VolumeMount) bool {
			return m.Name == spec.Volumes[i].Name && m.MountPath == tokenDir && m.ReadOnly
		})
		if mounted != (c.Name == "collector") {
			t.Errorf("%s 有没有令牌 = %v", c.Name, mounted)
		}
	}
}

// 关掉之后：没有账号、角色、令牌，也不抓；没有别的可采时连 Agent 都不装。Station 那边始终不抓
func TestKubelet_Off(t *testing.T) {
	ms := mustRender(t, render{cluster: newFakeCluster(t), set: []string{"agent.kubelet.enabled=false"}})
	if reached := append(kubeletsReached(agentCollectorOf(t, ms)), kubeletsReached(collectorOf(t, ms))...); len(reached) > 0 {
		t.Errorf("还在抓 %v", reached)
	}
	spec := agentOf(t, ms)
	if spec.ServiceAccountName != "" || slices.ContainsFunc(spec.Volumes, func(v corev1.Volume) bool { return v.Projected != nil }) || ms.find("ClusterRole", releaseNS+"-"+releaseName+"-agent") != nil {
		t.Errorf("不抓时不该有账号与令牌：%q", spec.ServiceAccountName)
	}
}

// 抓的正好是查询要的：Pod 与容器的用量、存储卷的用量都有自己的管道，推去 Station
func TestKubelet_CollectsWhatQueriesRead(t *testing.T) {
	c := agentCollectorOf(t, mustRender(t, render{cluster: newFakeCluster(t)}))
	for _, pipeline := range []string{"metrics/kubeletstats", "metrics/kubelet_volumes"} {
		if p := c.Service.Pipelines[pipeline]; !slices.Equal(p.Exporters, []string{"otlp_http"}) {
			t.Errorf("%s 送去 %v", pipeline, p.Exporters)
		}
	}
	conditions := fmt.Sprint(c.Processors["filter/kubeletstats"]["metric_conditions"])
	var kept []string
	for _, m := range quoted.FindAllStringSubmatch(conditions, -1) {
		kept = append(kept, m[1])
	}
	want := slices.Clone(query.KubeletStatsMetrics)
	slices.Sort(kept)
	slices.Sort(want)
	if !slices.Equal(kept, want) {
		t.Errorf("留下的是 %v，查询要的是 %v", kept, want)
	}
}
