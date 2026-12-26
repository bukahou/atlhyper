package sdk

import corev1 "k8s.io/api/core/v1"

// IsSidecar 这个初始化容器是不是 sidecar（restartPolicy: Always）：从启动一直跑到 Pod 结束，
// 和主容器一样占资源、会重启、会没就绪；K8s 把它写在初始化容器里只是为了排启动顺序
func IsSidecar(c *corev1.Container) bool {
	return c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways
}
