package charttest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// 每个组件用哪个身份跑。AtlHyper 自己的与 deploy/docker 里的镜像一致，别家的与它们官方镜像一致
var identities = map[string]int64{
	"controller":     10001,
	"agent":          10001,
	"web":            1001,
	"clickhouse":     101,   // 官方镜像里的 clickhouse
	"otel-collector": 10001, // 官方镜像的 USER
	"node-exporter":  65534, // 官方镜像的 USER nobody
}

// 用户与组是同一个数；只有挂了存储卷的给 fsGroup（卷建好时一般归 root，不给就写不进去）
func TestIdentity_PerComponent(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range mustRender(t, render{cluster: newFakeCluster(t)}) {
		template := podTemplate(m.object)
		if template == nil {
			continue
		}
		component := strings.TrimPrefix(m.name, releaseName+"-")
		seen[component] = true
		sc, want := template.Spec.SecurityContext, identities[component]
		if sc.RunAsUser == nil || sc.RunAsGroup == nil || *sc.RunAsUser != want || *sc.RunAsGroup != want {
			t.Errorf("%s 应当用 %d 跑：%+v", component, want, sc)
		}
		if sc.SeccompProfile == nil || sc.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault {
			t.Errorf("%s 应当用运行时默认的 seccomp", component)
		}
		stored := component == "controller" || component == "clickhouse"
		if (sc.FSGroup != nil) != stored || (stored && (*sc.FSGroup != want || sc.FSGroupChangePolicy == nil || *sc.FSGroupChangePolicy != corev1.FSGroupChangeOnRootMismatch)) {
			t.Errorf("%s 有没有存储卷 = %v，fsGroup 不对：%+v", component, stored, sc)
		}
	}
	if len(seen) != len(identities) {
		t.Errorf("渲染出来的组件是 %v", seen)
	}
}

// SQLite 的大排序写临时文件，依次找 /var/tmp、/tmp；根文件系统只读时两处都写不了，查询会报磁盘 I/O 错误。所以主控要有一处可写的 /tmp
func TestIdentity_ControllerHasWritableTmp(t *testing.T) {
	for _, m := range mustRender(t, render{cluster: newFakeCluster(t)}) {
		if m.kind != "Deployment" || m.name != releaseName+"-controller" {
			continue
		}
		spec := podTemplate(m.object).Spec
		mounted := slices.ContainsFunc(spec.Containers[0].VolumeMounts, func(v corev1.VolumeMount) bool { return v.Name == "tmp" && v.MountPath == "/tmp" && !v.ReadOnly })
		declared := slices.ContainsFunc(spec.Volumes, func(v corev1.Volume) bool { return v.Name == "tmp" && v.EmptyDir != nil })
		if !mounted || !declared {
			t.Error("主控没有可写的 /tmp")
		}
		return
	}
	t.Fatal("没有主控")
}

var (
	dockerUser = regexp.MustCompile(`(?m)^USER\s+(\S+)\s*$`)
	addedUser  = regexp.MustCompile(`adduser .*--uid (\d+) (\w+)`)
)

// 镜像里写的 USER 与安装包给的是同一个；镜像没写 USER 的由安装包指定，不用比
func TestIdentity_MatchesDockerfiles(t *testing.T) {
	for _, component := range []string{"controller", "agent", "web"} {
		raw, err := os.ReadFile(filepath.Join(repoRoot, "deploy/docker/Dockerfile."+component))
		if err != nil {
			t.Fatal(err)
		}
		users := dockerUser.FindAllStringSubmatch(string(raw), -1)
		if len(users) == 0 {
			t.Logf("Dockerfile.%s 没有写 USER", component)
			continue
		}
		user, _, _ := strings.Cut(users[len(users)-1][1], ":")
		for _, added := range addedUser.FindAllStringSubmatch(string(raw), -1) {
			if added[2] == user {
				user = added[1]
			}
		}
		if uid, err := strconv.ParseInt(user, 10, 64); err != nil || uid != identities[component] {
			t.Errorf("Dockerfile.%s 的 USER 是 %s，安装包用 %d", component, user, identities[component])
		}
	}
}

// 不用安装包、自己写清单或 docker run 的，要从 README 知道主控以谁运行、卷怎么交给它
func TestREADME_ControllerIdentity(t *testing.T) {
	uid := identities["controller"]
	for _, path := range readmes {
		content, err := os.ReadFile(filepath.Join(repoRoot, path))
		if err != nil {
			t.Fatal(err)
		}
		_, section, ok := strings.Cut(string(content), "docker build -f deploy/docker/Dockerfile.web")
		section, _, _ = strings.Cut(section, "\n### ")
		if !ok {
			t.Fatalf("%s 里没有构建镜像一节", path)
		}
		for _, want := range []string{fmt.Sprintf("`fsGroup: %d`", uid), fmt.Sprintf("`chown -R %d:%d", uid, uid)} {
			if !strings.Contains(section, want) {
				t.Errorf("%s 的镜像一节应写明 %s", path, want)
			}
		}
	}
}
