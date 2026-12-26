package charttest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// notes 装完时打印的那段说明。helm template 不打印它，所以在安装包的副本里把它放进一个 ConfigMap 再渲染
func notes(t *testing.T, r render) string {
	t.Helper()
	r.chart = t.TempDir()
	if err := os.CopyFS(r.chart, os.DirFS(chartDir)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(r.chart, "templates", "NOTES.txt")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"_notes.tpl": `{{ define "notes" }}` + string(raw) + `{{ end }}`,
		"notes.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata: { name: notes }\ndata: { notes: {{ include \"notes\" . | quote }} }\n",
	} {
		if err := os.WriteFile(filepath.Join(r.chart, "templates", name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return get[*corev1.ConfigMap](t, mustRender(t, r), "ConfigMap", "notes").Data["notes"]
}

// 以前 ClickHouse 单独一个 StatefulSet，它的卷不归 helm 管：升级后还在，但不再使用。
// 装完要说出来，并给出接着用它与删掉它的写法；⛔ 不替人删
func TestNotes_UnusedClickHouseVolume(t *testing.T) {
	const old = "data-" + releaseName + "-clickhouse-0"
	existing := existingSecretData()
	cluster := newFakeCluster(t).withSecret(secretName, existing).withClaim(claimName).withClaim(old)
	got := notes(t, render{cluster: cluster, upgrade: true})
	for _, want := range []string{old, "station.clickhouse.persistence.existingClaim=" + old, "kubectl -n " + releaseNS + " delete pvc " + old} {
		if !strings.Contains(got, want) {
			t.Errorf("说明里没有 %q", want)
		}
	}
	for name, r := range map[string]render{
		"没有旧卷":   {cluster: newFakeCluster(t).withSecret(secretName, existing).withClaim(claimName), upgrade: true},
		"接着用着旧卷": {cluster: cluster, upgrade: true, set: []string{"station.clickhouse.persistence.existingClaim=" + old}},
		"连不上集群，看不到有没有旧卷": {set: []string{"secrets.existingSecret=s"}},
	} {
		if got := notes(t, r); strings.Contains(got, "delete pvc") {
			t.Errorf("%s：不该提旧卷\n%s", name, got)
		}
	}
}

// 采不到节点指标时说一声，采得到时不说
func TestNotes_NodeMetrics(t *testing.T) {
	const missing = "Node metrics are not collected"
	for set, want := range map[string]bool{
		"agent.nodeExporter.enabled=true":  false,
		"agent.nodeExporter.enabled=false": true,
		"agent.nodeExporter.enabled=false,agent.nodeExporter.existingAddress=127.0.0.1:9100": false,
	} {
		if got := notes(t, render{set: []string{"secrets.existingSecret=s", set}}); strings.Contains(got, missing) != want {
			t.Errorf("%s：说了没有节点指标 = %v，want %v", set, !want, want)
		}
	}
}
