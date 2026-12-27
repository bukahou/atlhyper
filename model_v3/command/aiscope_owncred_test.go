package command

import (
	"strings"
	"testing"
)

// 交给 AI 的原始对象里不带 AtlHyper 自己的凭据：环境变量上直接写着的、ConfigMap 里放着的；别的照给
func TestNarrowObjectForAI_DropsOwnCredentials(t *testing.T) {
	const held = "placeholder-value"
	for name, c := range map[string]struct {
		raw    string
		fields int
		keeps  []string
	}{
		"Pod": {`{"kind":"Pod","spec":{"initContainers":[{"env":[{"name":"CLICKHOUSE_PASSWORD","value":"placeholder-value"}]}],
			"containers":[{"env":[{"name":"MASTER_JWT_SECRET","value":"placeholder-value"},{"name":"MASTER_TIMEZONE","value":"UTC"},{"name":"MASTER_ENCRYPTION_KEY","valueFrom":{"secretKeyRef":{"name":"s"}}}]}]}}`,
			2, []string{"MASTER_JWT_SECRET", "UTC", "secretKeyRef"}},
		"工作负载模板":    {`{"kind":"Deployment","spec":{"template":{"spec":{"containers":[{"env":[{"name":"AGENT_MASTER_TOKEN","value":"placeholder-value"}]}]}}}}`, 1, []string{"AGENT_MASTER_TOKEN"}},
		"定时任务":      {`{"kind":"CronJob","spec":{"jobTemplate":{"spec":{"template":{"spec":{"containers":[{"env":[{"name":"MASTER_ADMIN_PASSWORD","value":"placeholder-value"}]}]}}}}}}`, 1, nil},
		"ConfigMap": {`{"kind":"ConfigMap","data":{"MASTER_ENCRYPTION_KEY":"placeholder-value","MASTER_TIMEZONE":"UTC","AGENT_CLICKHOUSE_ENDPOINT":"clickhouse://reader:placeholder-value@db:9000"}}`, 2, []string{"UTC"}},
	} {
		out, fields, err := NarrowObjectForAI([]byte(c.raw))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), held) || fields != c.fields {
			t.Errorf("%s：去掉 %d 个，还剩 %s", name, fields, out)
		}
		for _, k := range c.keeps {
			if !strings.Contains(string(out), k) {
				t.Errorf("%s：%s 应照给：%s", name, k, out)
			}
		}
	}
	other := `{"kind":"Pod","spec":{"containers":[{"env":[{"name":"CLICKHOUSE_PASSWORD","value":"placeholder-value"},{"name":"DB_PASSWORD","value":"x"}]}]}}`
	if out, fields, _ := NarrowObjectForAI([]byte(other)); string(out) != other || fields != 0 {
		t.Errorf("别的应用的不动：%s", out)
	}
}
