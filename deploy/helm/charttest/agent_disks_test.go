package charttest

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"

	"AtlHyper/atlhyper_agent/nodemetrics/readset"
)

const disksName = releaseName + "-agent-disks"

// 默认不放：要特权的由人打开。Agent 不自己读节点时没有人送，打开了也不放
func TestDiskHealth_OffUnlessAsked(t *testing.T) {
	for _, set := range []string{"", "agent.diskHealth.enabled=true,agent.nodeExporter.enabled=false"} {
		r := render{cluster: newFakeCluster(t)}
		if set != "" {
			r.set = strings.Split(set, ",")
		}
		ms := mustRender(t, r)
		if ms.find("DaemonSet", disksName) != nil {
			t.Errorf("%q：放了读盘的小程序", set)
		}
		if got, given := containerEnv(t, ms, "agent", "agent")["AGENT_DISK_HEALTH_FILE"]; given {
			t.Errorf("%q：Agent 在等 %s", set, got)
		}
	}
}

// 特权只在读盘的那一个里，它没有网络、没有账号、只读地看设备；Agent 除了多读一个目录什么都没有变
func TestDiskHealth_PrivilegeStaysInItsOwnPod(t *testing.T) {
	plain := agentOf(t, mustRender(t, render{cluster: newFakeCluster(t)}))
	ms := mustRender(t, render{cluster: newFakeCluster(t), set: []string{"agent.diskHealth.enabled=true"}})

	disks := get[*appsv1.DaemonSet](t, ms, "DaemonSet", disksName).Spec.Template.Spec
	one := disks.Containers[0]
	if len(disks.Containers) != 1 || !slices.Equal(one.Command, []string{"/app/atlhyper-agent", "node-disks"}) || len(one.Args)+len(one.Env)+len(one.EnvFrom)+len(one.Ports) != 0 {
		t.Errorf("多了别的：%+v", one)
	}
	if disks.HostNetwork || disks.HostPID || disks.HostIPC || disks.AutomountServiceAccountToken == nil || *disks.AutomountServiceAccountToken {
		t.Error("要了用不着的：节点的网络、进程，或账号")
	}
	policy := get[*networkingv1.NetworkPolicy](t, ms, "NetworkPolicy", disksName).Spec
	if len(policy.Ingress)+len(policy.Egress) != 0 || len(policy.PolicyTypes) != 2 {
		t.Errorf("没有挡住网络：%+v", policy)
	}
	written := map[string]string{}
	for _, mount := range one.VolumeMounts {
		written[mount.MountPath] = hostPathOf(disks, mount.Name)
		if mount.MountPath == "/host/dev" && !mount.ReadOnly {
			t.Error("设备目录写得进")
		}
	}

	agent := agentOf(t, ms)
	container := agent.Containers[0]
	if p := container.SecurityContext.Privileged; p != nil && *p || container.SecurityContext.Capabilities == nil || len(container.SecurityContext.Capabilities.Add) > 0 {
		t.Error("Agent 得了特权")
	}
	if len(container.VolumeMounts) != len(plain.Containers[0].VolumeMounts)+1 {
		t.Error("Agent 多挂了别的")
	}
	for _, mount := range container.VolumeMounts {
		if from := hostPathOf(agent, mount.Name); mount.Name == "disk-health" && (!mount.ReadOnly || from == "" || from != written[mount.MountPath]) {
			t.Errorf("Agent 读的 %s 与写的 %s 不是同一个，或写得进", from, written[mount.MountPath])
		}
	}
	if got := containerEnv(t, ms, "agent", "agent")["AGENT_DISK_HEALTH_FILE"]; got != readset.NodeDisks {
		t.Errorf("Agent 去看 %q，小程序写在 %q", got, readset.NodeDisks)
	}
}

// 说明书三种语言写的名字、申请多少、留在节点上的目录，与装出来的一样
func TestREADME_DiskHealth(t *testing.T) {
	ms := mustRender(t, render{release: "atlhyper", cluster: newFakeCluster(t), set: []string{"agent.diskHealth.enabled=true"}})
	disks := get[*appsv1.DaemonSet](t, ms, "DaemonSet", "atlhyper-agent-disks").Spec.Template.Spec
	asked := disks.Containers[0].Resources.Requests
	facts := []string{"`atlhyper-agent-disks-…`", asked.Cpu().String() + " CPU", fmt.Sprintf("%d MiB", asked.Memory().Value()>>20), "`" + path.Dir(hostPathOf(disks, "disk-health")) + "`"}
	for _, readme := range readmes {
		content, err := os.ReadFile(filepath.Join(repoRoot, readme))
		if err != nil {
			t.Fatal(err)
		}
		for _, fact := range facts {
			if !strings.Contains(string(content), fact) {
				t.Errorf("%s 里没有 %s", readme, fact)
			}
		}
	}
}

func hostPathOf(spec corev1.PodSpec, name string) string {
	for _, volume := range spec.Volumes {
		if volume.Name == name && volume.HostPath != nil {
			return volume.HostPath.Path
		}
	}
	return ""
}
