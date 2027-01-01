package cluster

// ServiceRef 一个 K8s Service（命名空间、名字）
type ServiceRef struct {
	Namespace, Name string
}
