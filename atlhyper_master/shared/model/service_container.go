package model

// ServiceContainerSpec 一个容器的镜像与资源申请 / 上限（K8s 的写法，如 200m、512Mi；没写为空串）
type ServiceContainerSpec struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	// Sidecar 写成初始化容器、一直跑到 Pod 结束的（排在主容器后面）：和主容器一样占资源，还不能在这里改镜像、改资源
	Sidecar       bool   `json:"sidecar"`
	CPURequest    string `json:"cpuRequest"`
	CPULimit      string `json:"cpuLimit"`
	MemoryRequest string `json:"memoryRequest"`
	MemoryLimit   string `json:"memoryLimit"`
	// Envs 环境变量：字面值没有 workload.env.read 时由网关剥掉并标 valueHidden；引用（valueFrom）照给
	Envs []DetailEnv `json:"envs"`
	// EnvFromSecrets 用 envFrom 整份引用的 Secret 的名字（去重，按出现顺序）：它们的键名就是环境变量名，
	// 只给能看 Secret 的人，这里不展开、不算进 EnvCount；没有为空数组
	EnvFromSecrets []string `json:"envFromSecrets"`
}
