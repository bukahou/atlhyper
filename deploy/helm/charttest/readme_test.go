package charttest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"AtlHyper/model_v3/apm"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/yaml"
)

var readmes = []string{"README.md", "docs/static/readme/README_zh.md", "docs/static/readme/README_ja.md"}

// installSection README 里安装包那一节（到「从源码运行」之前）
func installSection(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(repoRoot, path))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(content), "（Helm）\n")
	if !ok {
		_, section, ok = strings.Cut(string(content), "(Helm)\n")
	}
	section, _, _ = strings.Cut(section, "\n### ")
	if !ok || section == "" {
		t.Fatalf("%s 里没有安装一节", path)
	}
	return section
}

var (
	codeBlock  = regexp.MustCompile("(?s)```bash\n(.*?)```")
	setFlag    = regexp.MustCompile(`--set (\S+)=`)
	fromSecret = regexp.MustCompile(`--from-literal=(\w+)=`)
	valueName  = regexp.MustCompile("`((?:[a-z][A-Za-z]+)(?:\\.[a-z][A-Za-z]+)+)`")
	shComment  = regexp.MustCompile(`(?:^|\s+)#.*`)
)

// otherCharts 说明书里提到的别人安装包的设置
var otherCharts = []string{"controller.metrics.enabled", "metrics.prometheus.buckets"}

// 三种语言写的命令一样（只有注释不同）；命令里的参数、建 Secret 的键安装包都认；提到的设置都真的有
func TestREADME_CommandsMatchChart(t *testing.T) {
	var defaults map[string]any
	raw, err := os.ReadFile(filepath.Join(chartDir, "values.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &defaults); err != nil {
		t.Fatal(err)
	}
	var first []string
	for _, path := range readmes {
		section := installSection(t, path)
		var commands []string
		for _, block := range codeBlock.FindAllStringSubmatch(section, -1) {
			commands = append(commands, shComment.ReplaceAllString(block[1], ""))
		}
		if first == nil {
			first = commands
		} else if !slices.Equal(first, commands) {
			t.Errorf("%s 的命令与 %s 的不一样", path, readmes[0])
		}
		mentioned := valueName.FindAllStringSubmatch(section, -1)
		old := oldNames(t, path)              // 对照表里 v3 的名字，另有测试核对
		old["station.collector.image"] = true // v3 之后有过、又去掉的，同一张表里说明
		for _, name := range otherCharts {
			old[name] = true
		}
		for _, m := range append(mentioned, setFlag.FindAllStringSubmatch(section, -1)...) {
			if !hasValue(defaults, strings.Split(m[1], ".")) && !old[m[1]] && !slices.Contains(apm.RequestDurationMetrics, m[1]) {
				t.Errorf("%s 提到的 %s 不在 values.yaml 里", path, m[1])
			}
		}
		if len(mentioned) < 10 {
			t.Errorf("%s 只认出 %d 处设置，这条测试的认法过时了", path, len(mentioned))
		}
		var keys []string
		for _, m := range fromSecret.FindAllStringSubmatch(section, -1) {
			keys = append(keys, m[1])
		}
		if !slices.Equal(keys, secretKeys) {
			t.Errorf("%s 建 Secret 的键是 %v，want %v", path, keys, secretKeys)
		}
	}
	// README 用的名字就是装出来的名字
	ms := mustRender(t, render{release: "atlhyper", cluster: newFakeCluster(t)})
	commands := strings.Join(first, "\n")
	for command, found := range map[string]bool{
		"secret atlhyper-secrets":      ms.find("Secret", "atlhyper-secrets") != nil,
		"svc/atlhyper-controller":      ms.find("Service", "atlhyper-controller") != nil,
		"statefulset/atlhyper-station": ms.find("StatefulSet", "atlhyper-station") != nil,
	} {
		if !strings.Contains(commands, command) || !found {
			t.Errorf("README 的 %q 与装出来的名字对不上", command)
		}
	}
}

func hasValue(values map[string]any, path []string) bool {
	value, ok := values[path[0]]
	if !ok || len(path) == 1 {
		return ok
	}
	next, isMap := value.(map[string]any)
	return isMap && hasValue(next, path[1:])
}

// README 写的「申请多少资源」与渲染出来的合计一致：全套（每节点的 Agent 另算）与不装遥测的
func TestREADME_ResourceTotals(t *testing.T) {
	for _, tt := range []struct {
		set                  []string
		cpu, memory, storage string
		perNode              string
		inREADME             string
	}{
		{nil, "1", "2752Mi", "21Gi", "70m 128Mi", "requests 1 CPU and 2.7 GiB of memory, plus 70m CPU and 128 MiB per node, and 21 GiB of volumes"},
		{[]string{"size=small"}, "225m", "704Mi", "21Gi", "20m 88Mi", "With `size=small` it requests 0.23 CPU and 0.7 GiB of memory, plus 20m CPU and 88 MiB per node; the volumes stay the same"},
		{[]string{"telemetry.enabled=false"}, "300m", "192Mi", "1Gi", "0 0", "without telemetry 0.3 CPU, 192 MiB and 1 GiB"},
	} {
		var cpu, memory, storage, nodeCPU, nodeMemory resource.Quantity
		for _, m := range mustRender(t, render{cluster: newFakeCluster(t), set: tt.set}) {
			if claim, ok := m.object.(*corev1.PersistentVolumeClaim); ok {
				storage.Add(*claim.Spec.Resources.Requests.Storage())
			}
			template := podTemplate(m.object)
			if template == nil {
				continue
			}
			toCPU, toMemory := &cpu, &memory
			if _, perNode := m.object.(*appsv1.DaemonSet); perNode {
				toCPU, toMemory = &nodeCPU, &nodeMemory
			}
			for _, c := range longRunning(template.Spec) {
				toCPU.Add(*c.Resources.Requests.Cpu())
				toMemory.Add(*c.Resources.Requests.Memory())
			}
		}
		if cpu.Cmp(resource.MustParse(tt.cpu)) != 0 || memory.Cmp(resource.MustParse(tt.memory)) != 0 || storage.Cmp(resource.MustParse(tt.storage)) != 0 {
			t.Errorf("%v：合计 %s CPU、%s 内存、%s 存储，want %s、%s、%s；改了默认值要一起改三份 README", tt.set, cpu.String(), memory.String(), storage.String(), tt.cpu, tt.memory, tt.storage)
		}
		if got := nodeCPU.String() + " " + nodeMemory.String(); got != tt.perNode {
			t.Errorf("%v：每台节点合计 %s，want %s；改了默认值要一起改三份 README", tt.set, got, tt.perNode)
		}
		if !strings.Contains(installSection(t, readmes[0]), tt.inREADME) {
			t.Errorf("README 里没有 %q", tt.inREADME)
		}
	}
}
