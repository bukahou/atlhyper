package k8s

import (
	"encoding/json"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// 快照里不带 AtlHyper 自己的凭据：直接写在环境变量上的去掉值、标 withheld；别的字面值照报
func TestConvertPodSpec_HidesOwnCredentials(t *testing.T) {
	const held = "placeholder-value"
	spec := corev1.PodSpec{
		InitContainers: []corev1.Container{{Name: "setup", Env: []corev1.EnvVar{{Name: "CLICKHOUSE_PASSWORD", Value: held}}}},
		Containers: []corev1.Container{{Name: "station", Env: []corev1.EnvVar{
			{Name: "AGENT_MASTER_TOKEN", Value: held}, {Name: "AGENT_LOG_LEVEL", Value: "info"},
			{Name: "AGENT_CLICKHOUSE_ENDPOINT", Value: "clickhouse://reader:" + held + "@db:9000"}}}},
	}
	for name, v := range map[string]any{"Pod": ConvertPod(&corev1.Pod{Spec: spec}), "模板": convertPodTemplate(&spec)} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if out := string(b); strings.Contains(out, held) || !strings.Contains(out, `"AGENT_MASTER_TOKEN","withheld":true`) || !strings.Contains(out, `"value":"info"`) {
			t.Errorf("%s：%s", name, out)
		}
	}
	other := ConvertPod(&corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{Env: []corev1.EnvVar{{Name: "CLICKHOUSE_PASSWORD", Value: held}}}}}})
	if e := other.Containers[0].Envs[0]; e.Value != held || e.Withheld {
		t.Errorf("别的应用的不动：%+v", e)
	}
}
