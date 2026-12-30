package charttest

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
)

// 应用的地址一直是同一个，后面是谁看 agent.applications.route；没有装 Agent 的自动直接送 Station。
// Agent 自己往 Station 送的地址是另一个，换来换去都不变：不然 Agent 会送给自己，也会跟着重启
func TestApplications_Route(t *testing.T) {
	noAgent := []string{"agent.nodeExporter.enabled=false", "agent.kubelet.enabled=false"}
	for name, tc := range map[string]struct {
		set              []string
		viaAgent, listen bool
	}{
		"默认":        {nil, true, true},
		"直接送":       {[]string{"agent.applications.route=station"}, false, false},
		"准备换过来":     {[]string{"agent.applications.route=prepare"}, false, true},
		"没有装 Agent": {noAgent, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			ms := mustRender(t, render{set: append([]string{"secrets.existingSecret=s"}, tc.set...)})
			service := get[*corev1.Service](t, ms, "Service", releaseName+"-otel-collector")
			ports := map[int32]int32{}
			for _, p := range service.Spec.Ports {
				ports[p.Port] = p.TargetPort.IntVal
			}
			wantPorts, policy, component := map[int32]int32{4317: 4317, 4318: 4318}, corev1.ServiceInternalTrafficPolicyCluster, "station"
			if tc.viaAgent {
				wantPorts, policy, component = map[int32]int32{4317: 19317, 4318: 19318}, corev1.ServiceInternalTrafficPolicyLocal, "agent"
			}
			if fmt.Sprint(ports) != fmt.Sprint(wantPorts) || service.Spec.InternalTrafficPolicy == nil || *service.Spec.InternalTrafficPolicy != policy ||
				service.Spec.Selector["app.kubernetes.io/component"] != component || !service.Spec.PublishNotReadyAddresses {
				t.Errorf("应用的 Service：%+v", service.Spec)
			}
			agent := ms.find("DaemonSet", releaseName+"-agent")
			if agent == nil {
				if ms.find("Service", releaseName+"-station") != nil {
					t.Error("没有 Agent，不用给它留地址")
				}
				return
			}
			env := containerEnv(t, ms, "agent", "agent")
			if listens := env["AGENT_APPS_GRPC_PORT"] != "" && env["AGENT_APPS_HTTP_PORT"] != ""; listens != tc.listen {
				t.Errorf("Agent 收不收应用的 = %v", listens)
			}
			// 还没有换到新版的那几台上的 Agent 没有开口：不能选中它们
			old := labels.Set{"app.kubernetes.io/name": "atlhyper", "app.kubernetes.io/instance": releaseName, "app.kubernetes.io/component": "agent"}
			if tc.viaAgent && labels.SelectorFromSet(service.Spec.Selector).Matches(old) {
				t.Error("选得中没有开口的旧 Agent")
			}
			station := get[*corev1.Service](t, ms, "Service", releaseName+"-station")
			if want := "http://" + station.Name + "." + releaseNS + ".svc:4318"; env["AGENT_STATION_URL"] != want || station.Spec.Selector["app.kubernetes.io/component"] != "station" {
				t.Errorf("Agent 送到 %s，要送到 %s（选 %v）", env["AGENT_STATION_URL"], want, station.Spec.Selector)
			}
		})
	}
}

// 换过来分两步时，第二步只动应用的 Service：Agent、Station 都不重启
func TestApplications_SecondStepTouchesOnlyTheService(t *testing.T) {
	common := []string{"secrets.existingSecret=s"}
	prepared := mustRender(t, render{set: append(common, "agent.applications.route=prepare")})
	switched := mustRender(t, render{set: common})
	var changed []string
	for _, m := range switched {
		if before := prepared.find(m.kind, m.name); !reflect.DeepEqual(before, m.object) {
			changed = append(changed, m.kind+"/"+m.name)
		}
	}
	if len(prepared) != len(switched) || fmt.Sprint(changed) != "[Service/"+releaseName+"-otel-collector]" {
		t.Errorf("变了 %v", changed)
	}
}

// 装完的说明：Windows、虚拟节点上装不了 Agent，那上面的应用送不出去，要点名并给出退路；准备换的写下一步
func TestNotes_Applications(t *testing.T) {
	linux := map[string]string{"kubernetes.io/os": "linux"}
	const back = "agent.applications.route=station"
	if said := notes(t, render{cluster: newFakeCluster(t).withNode("node-1", linux)}); strings.Contains(said, back) || !strings.Contains(said, "the Agent on the node") {
		t.Errorf("都装得了时：%s", said)
	}
	mixed := newFakeCluster(t).withNode("node-1", linux).withNode("win-1", map[string]string{"kubernetes.io/os": "windows"}).
		withNode("virtual-1", map[string]string{"kubernetes.io/os": "linux", "type": "virtual-kubelet"}).
		withNode("fargate-1", map[string]string{"kubernetes.io/os": "linux", "eks.amazonaws.com/compute-type": "fargate"})
	if said := notes(t, render{cluster: mixed}); !strings.Contains(said, "win-1, virtual-1, fargate-1\n") || strings.Contains(said, "node-1") || !strings.Contains(said, back) {
		t.Errorf("有装不了的：%s", said)
	}
	for i := range 6 {
		mixed.withNode(fmt.Sprintf("win-x%d", i), map[string]string{"kubernetes.io/os": "windows"})
	}
	if said := notes(t, render{cluster: mixed}); !strings.Contains(said, " and 4 more") {
		t.Errorf("很多台装不了：%s", said)
	}
	if said := notes(t, render{cluster: mixed, set: []string{back}}); strings.Contains(said, "win-1") {
		t.Errorf("已经直接送了：%s", said)
	}
	if said := notes(t, render{set: []string{"secrets.existingSecret=s", "agent.applications.route=prepare"}}); !strings.Contains(said, "agent.applications.route=agent") || !strings.Contains(said, "rollout status daemonset") {
		t.Errorf("准备换过来：%s", said)
	}
}
