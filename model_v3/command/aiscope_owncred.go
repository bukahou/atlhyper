package command

import "AtlHyper/model_v3/owncred"

// dropOwnCredentials 就地去掉一个 K8s 原始对象里 AtlHyper 自己的凭据：容器环境变量上直接写着的（名字照留），
// ConfigMap 里放着的。返回去掉了几处
func dropOwnCredentials(obj map[string]any) int {
	n := 0
	for _, part := range []string{"data", "binaryData"} {
		data, _ := obj[part].(map[string]any)
		if obj["kind"] != "ConfigMap" {
			break
		}
		for key, v := range data {
			if text, _ := v.(string); owncred.IsValue(key, text) {
				data[key] = ""
				n++
			}
		}
	}
	return n + dropFromPodSpecs(obj["spec"])
}

// podSpecContainers Pod 规格里放容器的几个列表
var podSpecContainers = []string{"containers", "initContainers", "ephemeralContainers"}

// dropFromPodSpecs 往下找到每一份 Pod 规格（Pod 自己的、工作负载模板的、CronJob 里任务模板的）
func dropFromPodSpecs(node any) int {
	m, ok := node.(map[string]any)
	if !ok {
		return 0
	}
	var envs []map[string]any
	own := false
	for _, list := range podSpecContainers {
		containers, _ := m[list].([]any)
		for _, c := range containers {
			container, _ := c.(map[string]any)
			items, _ := container["env"].([]any)
			for _, item := range items {
				if env, ok := item.(map[string]any); ok {
					name, _ := env["name"].(string)
					own = own || owncred.IsVariable(name)
					envs = append(envs, env)
				}
			}
		}
	}
	isCredential := owncred.IsValue
	if own {
		isCredential = owncred.IsValueInOwnPod
	}
	n := 0
	for _, env := range envs {
		name, _ := env["name"].(string)
		if value, _ := env["value"].(string); isCredential(name, value) {
			delete(env, "value")
			n++
		}
	}
	for _, key := range []string{"jobTemplate", "template", "spec"} {
		n += dropFromPodSpecs(m[key])
	}
	return n
}
