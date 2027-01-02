package charttest

import (
	"path"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

// clickhouseFiles ClickHouse 的容器里各个配置文件的内容，按挂的位置
func clickhouseFiles(t *testing.T, ms manifests) map[string]string {
	t.Helper()
	data := get[*corev1.ConfigMap](t, ms, "ConfigMap", releaseName+"-clickhouse").Data
	out := map[string]string{}
	for _, v := range containerOf(t, ms, "station", "clickhouse").VolumeMounts {
		if v.Name != "clickhouse-config" {
			continue
		}
		content, ok := data[v.SubPath]
		if !ok {
			t.Fatalf("%s 挂的是 ConfigMap 里没有的 %s", v.MountPath, v.SubPath)
		}
		out[v.MountPath] = content
	}
	return out
}

// 用户另加的 ClickHouse 设置各是单独一个文件，排在同一个目录里安装包自己的后面：ClickHouse 按文件名的次序合并，同一项以后面的为准。
// 没有写时一个文件都不多；写了的改一个字 Pod 也会重建（subPath 挂的文件不会自己跟着变）
func TestClickhouse_ExtraConfig(t *testing.T) {
	const (
		serverFile = "/etc/clickhouse-server/config.d/extra.xml"
		usersFile  = "/etc/clickhouse-server/users.d/extra.xml"
	)
	with := func(server, users string) manifests {
		values := "secrets: { existingSecret: own }\nstation:\n  clickhouse:\n"
		for key, text := range map[string]string{"extraServerConfig": server, "extraUsersConfig": users} {
			if text != "" {
				values += "    " + key + ": |\n      " + text + "\n"
			}
		}
		return mustRender(t, render{values: values})
	}
	const (
		server = `<clickhouse><text_log remove="remove"/></clickhouse>`
		users  = `<clickhouse><profiles><default><max_threads>4</max_threads></default></profiles></clickhouse>`
	)

	plain := clickhouseFiles(t, mustRender(t, render{set: []string{"secrets.existingSecret=own"}}))
	for _, file := range []string{serverFile, usersFile} {
		if _, ok := plain[file]; ok {
			t.Errorf("没有写另加的设置，却挂了 %s", file)
		}
	}

	both := clickhouseFiles(t, with(server, users))
	if got := strings.TrimSpace(both[serverFile]); got != server {
		t.Errorf("%s：%q", serverFile, got)
	}
	if got := strings.TrimSpace(both[usersFile]); got != users {
		t.Errorf("%s：%q", usersFile, got)
	}
	for file := range both {
		for _, extra := range []string{serverFile, usersFile} {
			if path.Dir(file) == path.Dir(extra) && file > extra {
				t.Errorf("%s 排在 %s 后面：用户写的会被它盖掉", file, extra)
			}
		}
	}

	onlyUsers := clickhouseFiles(t, with("", users))
	if _, ok := onlyUsers[serverFile]; ok || strings.TrimSpace(onlyUsers[usersFile]) != users {
		t.Errorf("只写了一份时只挂那一份：%v", onlyUsers)
	}

	checksum := func(ms manifests) string {
		return get[*appsv1.StatefulSet](t, ms, "StatefulSet", releaseName+"-station").Spec.Template.Annotations["checksum/config"]
	}
	if a, b := checksum(with(server, users)), checksum(with(strings.Replace(server, "text_log", "trace_log", 1), users)); a == "" || a == b {
		t.Errorf("改了另加的设置，Pod 不会重建：%q、%q", a, b)
	}
}
