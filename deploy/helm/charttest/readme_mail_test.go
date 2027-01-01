package charttest

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/self/config"
)

// 三份 README 里「发件服务器由部署配置给」的那段 values 照抄就能用：主控读的几项一项不少，用户名与密码从写明的那个 Secret 里取，不写在 values 里
func TestREADME_MailServerValues(t *testing.T) {
	var wanted []string
	for f := range reflect.TypeFor[config.SMTPConfig]().Fields() {
		wanted = append(wanted, f.Tag.Get("env"))
	}
	slices.Sort(wanted)
	for _, path := range readmes {
		content, err := os.ReadFile(filepath.Join(repoRoot, path))
		if err != nil {
			t.Fatal(err)
		}
		var values string
		for _, block := range yamlBlock.FindAllStringSubmatch(string(content), -1) {
			if strings.Contains(block[1], "MASTER_SMTP_") {
				values = block[1]
			}
		}
		ms := mustRender(t, render{set: []string{"secrets.existingSecret=own"}, values: values})
		given, fromSecret := map[string]bool{}, map[string]string{}
		for _, e := range podTemplate(ms.find("Deployment", "atlhyper-controller")).Spec.Containers[0].Env {
			if !strings.HasPrefix(e.Name, "MASTER_SMTP_") {
				continue
			}
			given[e.Name] = true
			if e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil {
				fromSecret[e.Name] = e.ValueFrom.SecretKeyRef.Name + "/" + e.ValueFrom.SecretKeyRef.Key
			}
		}
		if got := slices.Sorted(maps.Keys(given)); !slices.Equal(got, wanted) {
			t.Errorf("%s 给了 %v，主控要 %v", path, got, wanted)
		}
		if want := (map[string]string{"MASTER_SMTP_USERNAME": "atlhyper-smtp/username", "MASTER_SMTP_PASSWORD": "atlhyper-smtp/password"}); !maps.Equal(fromSecret, want) {
			t.Errorf("%s 从 Secret 取的是 %v", path, fromSecret)
		}
		for _, needed := range []string{"create secret generic atlhyper-smtp", "--from-literal=username=", "--from-literal=password="} {
			if !strings.Contains(string(content), needed) {
				t.Errorf("%s 没写怎么建这个 Secret：%s", path, needed)
			}
		}
	}
}
