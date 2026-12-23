package charttest

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"

	"AtlHyper/atlhyper_master_v2/backup/command"
)

var (
	heredoc      = regexp.MustCompile(`(?s)kubectl -n atlhyper apply -f - <<EOF\n(.*?)\nEOF\n`)
	execCommand  = regexp.MustCompile(`exec (?:-i )?deployment/atlhyper-controller -- (\./\S+) (\w+) (\S+)`)
	waitSelector = regexp.MustCompile(`wait --for=delete pod -l (\S+)`)
	entrypoint   = regexp.MustCompile(`(?m)^ENTRYPOINT \["([^"]+)"\]$`)
)

// README 的备份与还原照抄就能用：程序的名字与子命令都对；还原用的 Pod 与主控同一个身份、同一个卷、同一个挂载点；
// 等主控停下时用的标签选得中它
func TestREADME_BackupAndRestoreMatchChart(t *testing.T) {
	section := installSection(t, readmes[0])
	controller := get[*appsv1.Deployment](t, mustRender(t, render{release: "atlhyper", cluster: newFakeCluster(t)}), "Deployment", "atlhyper-controller")
	pod := controller.Spec.Template.Spec
	data := pod.Containers[0].VolumeMounts[slices.IndexFunc(pod.Containers[0].VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == "data" })]
	claim := pod.Volumes[slices.IndexFunc(pod.Volumes, func(v corev1.Volume) bool { return v.Name == "data" })].PersistentVolumeClaim.ClaimName

	dockerfile, err := os.ReadFile(filepath.Join(repoRoot, "deploy/docker/Dockerfile.controller"))
	if err != nil {
		t.Fatal(err)
	}
	program := entrypoint.FindSubmatch(dockerfile)
	take := execCommand.FindStringSubmatch(section)
	if program == nil || take == nil || take[1] != string(program[1]) {
		t.Fatalf("备份的命令应当是 %q：%v", program, take)
	}
	if !strings.HasPrefix(take[3], data.MountPath+"/") {
		t.Errorf("备份应当写在数据卷 %s 里（别处换了 Pod 就没了）：%s", data.MountPath, take[3])
	}

	block := heredoc.FindStringSubmatch(section)
	if block == nil {
		t.Fatal("README 里没有还原用的 Pod")
	}
	object, _, err := strictDecoder.Decode([]byte(block[1]), nil, nil)
	if err != nil {
		t.Fatalf("还原用的 Pod 解析不过：%v", err)
	}
	restore := object.(*corev1.Pod).Spec
	container := restore.Containers[0]
	if restore.RestartPolicy != corev1.RestartPolicyNever {
		t.Error("还原只跑一次，不能失败了又重来")
	}
	if got, want := restore.SecurityContext, pod.SecurityContext; got == nil || *got.RunAsUser != *want.RunAsUser || *got.RunAsGroup != *want.RunAsGroup || got.FSGroup == nil || *got.FSGroup != *want.FSGroup {
		t.Errorf("还原要用主控的身份，否则还原出来的库主控写不进：%+v", got)
	}
	if v := restore.Volumes[0]; v.PersistentVolumeClaim == nil || v.PersistentVolumeClaim.ClaimName != claim || container.VolumeMounts[0].Name != v.Name || container.VolumeMounts[0].MountPath != data.MountPath {
		t.Errorf("还原要挂主控的卷 %s 到 %s：%+v %+v", claim, data.MountPath, restore.Volumes, container.VolumeMounts)
	}
	if container.Image != "$IMAGE" || !strings.Contains(section, `IMAGE=$(kubectl -n atlhyper get deployment/atlhyper-controller -o jsonpath='{.spec.template.spec.containers[0].image}')`) {
		t.Errorf("还原要用主控现在的镜像：%s", container.Image)
	}
	if len(container.Args) != 2 || container.Args[1] != take[3] {
		t.Errorf("还原的应当是上面备份的那一份 %s：%v", take[3], container.Args)
	}
	// 子命令的名字程序认得（不认识的退出码是 2）
	for _, args := range [][]string{{take[2], "--help"}, {container.Args[0], "--help"}} {
		if code := command.Run(args, io.Discard, io.Discard); code != 0 {
			t.Errorf("主控程序不认 %v", args)
		}
	}

	wait := waitSelector.FindStringSubmatch(section)
	if wait == nil {
		t.Fatal("还原之前要等主控停下")
	}
	selector, err := labels.Parse(wait[1])
	if err != nil || !selector.Matches(labels.Set(controller.Spec.Template.Labels)) {
		t.Errorf("%s 选不中主控的 Pod %v", wait[1], controller.Spec.Template.Labels)
	}
	for _, m := range mustRender(t, render{release: "atlhyper", cluster: newFakeCluster(t)}) {
		if template := podTemplate(m.object); template != nil && m.name != controller.Name && selector.Matches(labels.Set(template.Labels)) {
			t.Errorf("%s 还选中了 %s，等不到它停", wait[1], m.name)
		}
	}
}
