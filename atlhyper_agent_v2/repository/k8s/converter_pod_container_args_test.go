package k8s

import (
	"encoding/json"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	"AtlHyper/model_v3/cluster"
)

// 启动命令与参数里可能写着口令，Pod 的容器不带它们
func TestConvertPodContainer_LeavesOutCommandLine(t *testing.T) {
	spec := corev1.Container{Name: "cache", Image: "redis:7", Command: []string{"redis-server", "--masterauth", "placeholder-password"}, Args: []string{"--requirepass", "placeholder-password"}}
	raw, err := json.Marshal([]cluster.PodContainerDetail{convertPodContainer(&spec, corev1.ContainerStatus{})})
	if err != nil {
		t.Fatal(err)
	}
	if text := string(raw); !strings.Contains(text, "redis:7") || strings.Contains(text, "placeholder-password") {
		t.Errorf("应有镜像、没有启动参数：%s", text)
	}
}
