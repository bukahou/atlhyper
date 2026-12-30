package charttest

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/util/yaml"
)

var yamlBlock = regexp.MustCompile("(?s)```yaml\n(.*?)```")

// oldNames 「从 v3 升级」的对照表里旧名字那一格写到的
func oldNames(t *testing.T, path string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, cells := range tableRows(t, path, "v3") {
		for _, name := range names(cells[0]) {
			out[name] = true
		}
	}
	return out
}

// 对照表与安装包自己报的一致，而且写全了：v3 的每一个设置，改了名字的在表里都找得到，表里给的新名字就是报错里给的
func TestREADME_RenamedValues(t *testing.T) {
	current := readValues(t, filepath.Join(chartDir, "values.yaml"))
	var renamed []string
	for _, old := range leafPaths("", readValues(t, oldDefaults)) {
		if !hasValue(current, strings.Split(old, ".")) {
			renamed = append(renamed, old)
		}
	}
	// 一次写上全部旧名字，看安装包说的新名字
	var set strings.Builder
	for _, old := range renamed {
		set.WriteString("," + old + "=x")
	}
	_, err := render{set: []string{strings.TrimPrefix(set.String(), ",")}}.run(t)
	if err == nil {
		t.Fatal("写了旧名字应当失败")
	}
	said := reported(err)
	for _, path := range readmes {
		table := map[string]string{} // 旧 → 新；.* 是「下面的都是」
		for _, cells := range tableRows(t, path, "v3") {
			from, to := names(cells[0]), names(cells[1])
			for i, old := range from {
				table[old] = to[min(i, len(to)-1)]
			}
		}
		for _, old := range renamed {
			now := inTable(table, old)
			if now == "" {
				t.Errorf("%s 的对照表里没有 %s（现在叫 %s）", path, old, said[old])
			} else if now != said[old] {
				t.Errorf("%s：%s 写成了 %s，安装包说的是 %s", path, old, now, said[old])
			}
		}
	}
}

// inTable 按最长的前缀找：写了 clickhouse.* 与 clickhouse.retention 时后者为准
func inTable(table map[string]string, old string) string {
	if now, ok := table[old]; ok {
		return now
	}
	for prefix := old; ; {
		cut := strings.LastIndex(prefix, ".")
		if cut < 0 {
			return ""
		}
		prefix = prefix[:cut]
		if now, ok := table[prefix+".*"]; ok {
			return strings.TrimSuffix(now, "*") + strings.TrimPrefix(old, prefix+".")
		}
		if now, ok := table[prefix]; ok {
			return now
		}
	}
}

// 「接着用旧数据」写的那几行设置照抄进文件就能装，Station 挂的就是 v3 留下的那个卷；
// 卷的名字与装完的说明里写的是同一个
func TestREADME_KeepOldTelemetry(t *testing.T) {
	const old = "data-atlhyper-clickhouse-0" // v3 的 StatefulSet atlhyper-clickhouse 建的
	for _, path := range readmes {
		var block []string
		for _, b := range yamlBlock.FindAllStringSubmatch(installSection(t, path), -1) {
			// 带 apiVersion 的是给 K8s 应用的对象，带 services 的是 Compose 文件，都不是安装包的设置
			if !strings.Contains(b[1], "apiVersion:") && !strings.Contains(b[1], "services:\n") {
				block = b
				break
			}
		}
		if block == nil {
			t.Errorf("%s 没有写怎么接着用旧数据", path)
			continue
		}
		var values map[string]any
		if err := yaml.Unmarshal([]byte(block[1]), &values); err != nil {
			t.Fatal(err)
		}
		mounted := ""
		for _, v := range stationOf(t, mustRender(t, render{cluster: newFakeCluster(t), values: block[1]})).Spec.Template.Spec.Volumes {
			if v.PersistentVolumeClaim != nil {
				mounted = v.PersistentVolumeClaim.ClaimName
			}
		}
		if mounted != old {
			t.Errorf("%s：照着写之后 Station 挂的是 %q，want %q", path, mounted, old)
		}
	}
	cluster := newFakeCluster(t).withSecret(secretName, existingSecretData()).withClaim(claimName).withClaim(old)
	if !strings.Contains(notes(t, render{release: "atlhyper", cluster: cluster, upgrade: true}), "pvc "+old) {
		t.Errorf("装完的说明里指出的不是 %s", old)
	}
}
