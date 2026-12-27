package charttest

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// claims 一套安装占着的东西：它建的对象，它在每台节点上开的端口、写的目录。两套里有一样相同，第二套就装不上或起不来
func claims(ms manifests) (out []string) {
	for _, m := range ms {
		out = append(out, fmt.Sprintf("%s %s/%s", m.kind, m.namespace, m.name))
		template := podTemplate(m.object)
		if template == nil {
			continue
		}
		for _, c := range allContainers(template.Spec) {
			for _, p := range c.Ports {
				if p.HostPort != 0 || template.Spec.HostNetwork {
					out = append(out, fmt.Sprintf("节点的端口 %d", p.ContainerPort))
				}
			}
			for _, mount := range c.VolumeMounts {
				if dir, _, readOnly := mountedFrom(template.Spec, c, mount.MountPath); dir != "" && !readOnly {
					out = append(out, "节点的目录 "+dir)
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// clash 两套里都有的
func clash(first, second manifests) (out []string) {
	taken := claims(first)
	for _, claim := range claims(second) {
		if slices.Contains(taken, claim) {
			out = append(out, claim)
		}
	}
	return out
}

// 同一个集群装两套：对象的名字与节点上的目录本来就不重（没有命名空间的对象，名字里带着命名空间与安装名），
// 每台节点上的三个端口要改。什么都不改时正好撞在这三个上
func TestTwoInstalls_OnlyPortsNeedChanging(t *testing.T) {
	common := []string{"secrets.existingSecret=s", "agent.containerLogs.namespaces={shop}"} // 收日志时才在节点上写东西
	first := mustRender(t, render{set: common})
	for _, m := range first {
		if clusterScoped := strings.HasPrefix(m.kind, "ClusterRole"); clusterScoped != (m.namespace == "") {
			t.Errorf("%s/%s 的命名空间写得不对：%q", m.kind, m.name, m.namespace)
		}
	}
	for name, second := range map[string]render{
		"另一个命名空间、名字相同": {namespace: "other"},
		"另一个命名空间、名字不同": {namespace: "other", release: "second"},
		"同一个命名空间、名字不同": {release: "second"},
	} {
		t.Run(name, func(t *testing.T) {
			second.set = common
			if got, want := clash(first, mustRender(t, second)), []string{"节点的端口 19100", "节点的端口 19133", "节点的端口 19888"}; !slices.Equal(got, want) {
				t.Errorf("什么都不改时撞在 %v，want %v", got, want)
			}
			second.set = append(slices.Clone(common), "agent.ports.nodeExporter=19200", "agent.ports.health=19233", "agent.ports.selfMetrics=19988")
			if got := clash(first, mustRender(t, second)); len(got) > 0 {
				t.Errorf("改了端口仍撞在 %v", got)
			}
		})
	}
}
