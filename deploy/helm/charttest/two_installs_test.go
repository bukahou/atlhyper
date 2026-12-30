package charttest

import (
	"fmt"
	"regexp"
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
// 每台节点上的几个端口要改。什么都不改时正好撞在这几个上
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
			if got, want := clash(first, mustRender(t, second)), []string{"节点的端口 19133", "节点的端口 19317", "节点的端口 19318", "节点的端口 19888"}; !slices.Equal(got, want) {
				t.Errorf("什么都不改时撞在 %v，want %v", got, want)
			}
			second.set = append(slices.Clone(common), "agent.ports.health=19233", "agent.ports.selfMetrics=19988", "agent.ports.applicationsGrpc=19417", "agent.ports.applicationsHttp=19418")
			if got := clash(first, mustRender(t, second)); len(got) > 0 {
				t.Errorf("改了端口仍撞在 %v", got)
			}
		})
	}
}

// 命名空间与安装名里都可以有连字符：shop 里装 dev、shop-dev 里装 atlhyper，集群级对象的名字也不许一样
func TestTwoInstalls_ClusterNamesKeepNamespaceApart(t *testing.T) {
	ports := []string{"secrets.existingSecret=s", "agent.ports.health=19233", "agent.ports.selfMetrics=19988", "agent.ports.applicationsGrpc=19417", "agent.ports.applicationsHttp=19418"}
	first := mustRender(t, render{namespace: "shop", release: "dev", set: []string{"secrets.existingSecret=s"}})
	second := mustRender(t, render{namespace: "shop-dev", release: "atlhyper", set: ports})
	if got := clash(first, second); len(got) > 0 {
		t.Errorf("两套撞在 %v", got)
	}
}

var (
	installCommand = regexp.MustCompile(`helm install (\S+) `)
	namespaceFlag  = regexp.MustCompile(`--namespace (\S+)`)
	setPair        = regexp.MustCompile(`--set (\S+)`)
)

// README 里装第一套与第二套的两条命令照抄下来，两套不撞，集群名也不同
func TestREADME_SecondInstall(t *testing.T) {
	var installs []manifests
	var clusters []string
	for _, block := range codeBlock.FindAllStringSubmatch(installSection(t, readmes[0]), -1) {
		release := installCommand.FindStringSubmatch(block[1])
		if release == nil {
			continue
		}
		r := render{bare: true, release: release[1], namespace: namespaceFlag.FindStringSubmatch(block[1])[1], set: []string{"secrets.existingSecret=s"}}
		for _, m := range setPair.FindAllStringSubmatch(block[1], -1) {
			r.set = append(r.set, m[1])
			if id, ok := strings.CutPrefix(m[1], "clusterId="); ok {
				clusters = append(clusters, id)
			}
		}
		installs = append(installs, mustRender(t, r))
	}
	// 三条：装第一套的、v4 发布之前装第一套的（只多写了镜像）、装第二套的
	if len(installs) != 3 || len(clusters) != 3 || clusters[0] != clusters[1] {
		t.Fatalf("README 里应当有三条安装的命令，都给了集群名：%d 条，%v", len(installs), clusters)
	}
	installs, clusters = installs[1:], clusters[1:]
	if got := clash(installs[0], installs[1]); len(got) > 0 || clusters[0] == clusters[1] {
		t.Errorf("照着 README 装两套，撞在 %v；集群名 %v", got, clusters)
	}
}
