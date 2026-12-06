package model

// HPAItem HPA 列表项（形状级：扩缩的对象、上下限、现在与想要的副本数、按什么扩缩）
type HPAItem struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	// Target 扩缩的对象，写成 Kind/名字（如 Deployment/web）
	Target          string          `json:"target"`
	MinReplicas     int32           `json:"minReplicas"`
	MaxReplicas     int32           `json:"maxReplicas"`
	CurrentReplicas int32           `json:"currentReplicas"`
	DesiredReplicas int32           `json:"desiredReplicas"`
	Metrics         []HPAMetricItem `json:"metrics"`
	// LastScaleTime 上次改副本数的时刻；从没调过为空串
	LastScaleTime string `json:"lastScaleTime"`
}

// HPAMetricItem 按什么扩缩：资源或指标名（cpu、memory、指标名）与目标（「80%」或数量）
type HPAMetricItem struct {
	Name   string `json:"name"`
	Target string `json:"target"`
}

// HTTPRouteItem HTTPRoute 列表项（形状级：域名、挂在哪个 Gateway、转给哪些 Service）
type HTTPRouteItem struct {
	Name      string   `json:"name"`
	Namespace string   `json:"namespace"`
	Hostnames []string `json:"hostnames"`
	Parents   []string `json:"parents"`
	Backends  []string `json:"backends"`
	Rules     int      `json:"rules"`
	// Accepted 挂的 Gateway 都接受了它；还没有状态为 null
	Accepted  *bool  `json:"accepted"`
	CreatedAt string `json:"createdAt"`
	Age       string `json:"age"`
}
