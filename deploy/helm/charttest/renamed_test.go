package charttest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/util/yaml"
)

// oldDefaults 改名之前最后一版（v3.0.0）的 values.yaml 原样：旧名字的完整清单从它里面取，⛔ 不改
const oldDefaults = "testdata/values-v3.0.0.yaml"

func readValues(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]any
	if err := yaml.Unmarshal(raw, &values); err != nil {
		t.Fatal(err)
	}
	return values
}

// leafPaths 一份 values 里全部的设置，写成 a.b.c；空的表（如 nodeSelector: {}）算一项
func leafPaths(prefix string, values map[string]any) []string {
	var out []string
	for key, value := range values {
		if table, ok := value.(map[string]any); ok && len(table) > 0 {
			out = append(out, leafPaths(prefix+key+".", table)...)
			continue
		}
		out = append(out, prefix+key)
	}
	slices.Sort(out)
	return out
}

// valueAt 只写一项设置的 values 文件；值给什么都行，旧名字一出现就该失败
func valueAt(path string) string {
	var out strings.Builder
	keys := strings.Split(path, ".")
	for depth, key := range keys {
		out.WriteString(strings.Repeat("  ", depth) + key + ":")
		if depth == len(keys)-1 {
			out.WriteString(" x")
		}
		out.WriteString("\n")
	}
	return out.String()
}

var renamedLine = regexp.MustCompile(`(?m)^\s+(\S+) -> (\S+)`)

// reported 报错里列出的「旧名字 → 新名字」
func reported(err error) map[string]string {
	out := map[string]string{}
	for _, line := range renamedLine.FindAllStringSubmatch(err.Error(), -1) {
		out[line[1]] = line[2]
	}
	return out
}

// 每一个旧名字：要么现在还是这个名字，要么写了就失败、说出新名字，而且新名字真的有；去掉了的（页面单独一份时的那几项）说不用写了。⛔ 不能当没写
func TestRenamed_EveryOldNameSaysTheNewOne(t *testing.T) {
	current := readValues(t, filepath.Join(chartDir, "values.yaml"))
	gone := [][2]string{ // 去掉了的，与说的原因
		{"web.", "the web UI is part of the Master now"},
		{"nodeExporter.image.", "the Agent reads the node itself"},
		{"collector.image.", "part of the Station image"},
		{"nodeExporter.resources.", "use agent.collector.resources for all of it"},
	}
	renamed := 0
	for _, old := range leafPaths("", readValues(t, oldDefaults)) {
		if hasValue(current, strings.Split(old, ".")) {
			continue
		}
		renamed++
		_, err := render{set: []string{"secrets.existingSecret=s"}, values: valueAt(old)}.run(t)
		if err == nil {
			t.Errorf("%s 已经不用了，写了却没有失败", old)
			continue
		}
		now := reported(err)[old]
		if i := slices.IndexFunc(gone, func(g [2]string) bool { return strings.HasPrefix(old+".", g[0]) }); i >= 0 {
			if now != "none" || !strings.Contains(err.Error(), gone[i][1]) {
				t.Errorf("%s 不用了，应当说清楚：%v", old, err)
			}
			continue
		}
		if now == "" || !hasValue(current, strings.Split(now, ".")) {
			t.Errorf("%s 的新名字是 %q，values.yaml 里没有它。报错：%v", old, now, err)
		}
	}
	if renamed < 40 {
		t.Fatalf("只有 %d 个旧名字，这条测试没有起作用", renamed)
	}
}

// 几处写了旧名字的一次说全；写在旧名字下面的错别字、带点的键也照着说
func TestRenamed_AllAtOnce(t *testing.T) {
	_, err := render{set: []string{"secrets.existingSecret=s"}, values: `
controller: { publicURL: "https://atlhyper.example.com", persistence: { size: 2Gi } }
agent: { rbac: { readOnly: true }, nodeSelector: { disk: ssd } }
clickhouse: { retention: 24h, persistance: { size: 5Gi } }
collector: { tolerations: [{ operator: Exists }] }
web: { resources: { limits: { memory: 1Gi } } }
`}.run(t)
	if err == nil {
		t.Fatal("应当失败")
	}
	want := map[string]string{
		"controller.publicURL": "master.publicURL", "controller.persistence.size": "master.persistence.size",
		"agent.rbac.readOnly": "station.rbac.readOnly", "agent.nodeSelector.disk": "station.nodeSelector.disk",
		"clickhouse.retention": "station.retention", "clickhouse.persistance.size": "station.clickhouse.persistance.size",
		"collector.tolerations": "station.tolerations", "web.resources.limits.memory": "none",
	}
	got := reported(err)
	for old, now := range want {
		if got[old] != now {
			t.Errorf("%s 说成了 %q，want %q", old, got[old], now)
		}
	}
	if len(got) != len(want) {
		t.Errorf("列出了 %d 项，want %d：%v", len(got), len(want), err)
	}
}

// 用 --set 旧名字=null 把上一次安装留下的旧名字去掉：不算写了
func TestRenamed_NullIsNotSet(t *testing.T) {
	if _, err := (render{set: []string{"secrets.existingSecret=s", "controller=null", "agent.rbac=null", "web=null"}}).run(t); err != nil {
		t.Errorf("去掉旧名字之后应当能装：%v", err)
	}
}

// 从旧版 helm upgrade --reuse-values：helm 拿旧版的默认值整个顶替新版的，master、station 都不存在。
// 也要说出新名字与该怎么升级，⛔ 不能是一句空指针
func TestRenamed_ReuseValuesFromOldVersion(t *testing.T) {
	chart := t.TempDir()
	if err := os.CopyFS(chart, os.DirFS(chartDir)); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(oldDefaults)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chart, "values.yaml"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = render{chart: chart, set: []string{"secrets.existingSecret=s"}}.run(t)
	if err == nil {
		t.Fatal("应当失败")
	}
	for _, want := range []string{"controller.timezone -> master.timezone", "nodeExporter.image -> none", "nodeExporter.existingService.name -> agent.nodeExporter.existingAddress", "web.imageTag -> none", "--reuse-values", "helm get values", "-o yaml"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("没有说 %q：%v", want, err)
		}
	}
}

// v3 之后又去掉的：自带的 node_exporter、单独的采集器镜像都没有了，带着它们的设置升级时说清楚；同一段里还在用的照常
func TestRemoved_SinceV3(t *testing.T) {
	for old, why := range map[string]string{
		"agent.nodeExporter.image=example.com/node-exporter:v1": "the Agent reads the node itself",
		"agent.nodeExporter.resources.limits.memory=64Mi":       "use agent.collector.resources for all of it",
		"station.collector.image=example.com/collector:v1":      "part of the Station image",
		"agent.ports.nodeExporter=19200":                        "without opening a port",
	} {
		_, err := render{set: []string{"secrets.existingSecret=s", old}}.run(t)
		name, _, _ := strings.Cut(old, "=")
		if err == nil {
			t.Errorf("%s 不用了，写了却没有失败", name)
		} else if reported(err)[name] != "none" || !strings.Contains(err.Error(), why) {
			t.Errorf("%s 没有说清楚：%v", name, err)
		}
	}
	mustRender(t, render{set: []string{"secrets.existingSecret=s", "agent.nodeExporter.enabled=false", "agent.nodeExporter.existingAddress=127.0.0.1:9100", "agent.ports.health=19233"}})
}
