// atlhyper_master_v2/model/resource_detail_workload.go
// 资源抽屉：工作负载与 Pod 的详情（GET /api/v2/{kind}/detail）
package model

// WorkloadReplicas 副本：应有、就绪、可用、已更新到新版本
type WorkloadReplicas struct {
	Desired   int32 `json:"desired"`
	Ready     int32 `json:"ready"`
	Available int32 `json:"available"`
	Updated   int32 `json:"updated"`
}

// DeploymentDetail Deployment 抽屉
type DeploymentDetail struct {
	Name       string            `json:"name"`
	Namespace  string            `json:"namespace"`
	Status     ViewStatus        `json:"status"` // 同清单：ready / updating / degraded / down / stopped
	Replicas   WorkloadReplicas  `json:"replicas"`
	Strategy   DetailStrategy    `json:"strategy"`
	Selector   string            `json:"selector"`
	Paused     bool              `json:"paused"`
	CreatedAt  string            `json:"createdAt"`
	UpdatedAt  *string           `json:"updatedAt"` // 最近一次发布（变更记录）；没有记录为 null
	Containers []DetailContainer `json:"containers"`
	Pods       []DetailPod       `json:"pods"` // 不正常的在前
	// PodsCollection Pod 那一节这一轮采没采到（Pod 与 ReplicaSet 两类里差的那一类；与列表同一个判断）：没采到时 pods 为空不代表没有
	PodsCollection ListCollection `json:"podsCollection"`
	Services       []DetailRef    `json:"services"` // 选中它的 Pod 的 Service（「看服务详情」）
	// OwnWorkload 是 AtlHyper 自己的工作负载：镜像与副本数去部署清单里改，页面上不给改
	OwnWorkload bool `json:"ownWorkload"`
}

// DetailVolumeClaim StatefulSet 每个实例的存储模板
type DetailVolumeClaim struct {
	Name         string   `json:"name"`
	Storage      string   `json:"storage"`
	StorageClass string   `json:"storageClass"`
	AccessModes  []string `json:"accessModes"`
}

// StatefulSetDetail StatefulSet 抽屉
type StatefulSetDetail struct {
	Name         string              `json:"name"`
	Namespace    string              `json:"namespace"`
	Status       ViewStatus          `json:"status"`
	Replicas     WorkloadReplicas    `json:"replicas"`
	Strategy     DetailStrategy      `json:"strategy"`
	ServiceName  string              `json:"serviceName"`
	CreatedAt    string              `json:"createdAt"`
	VolumeClaims []DetailVolumeClaim `json:"volumeClaims"`
	Containers   []DetailContainer   `json:"containers"`
	Pods         []DetailPod         `json:"pods"`
	// PodsCollection Pod 那一节这一轮采没采到（同 DeploymentDetail.PodsCollection，只看 Pod 那一类）
	PodsCollection ListCollection `json:"podsCollection"`
}

// DaemonSetDetail DaemonSet 抽屉
type DaemonSetDetail struct {
	Name      string     `json:"name"`
	Namespace string     `json:"namespace"`
	Status    ViewStatus `json:"status"`
	Desired   int32      `json:"desired"`
	Ready     int32      `json:"ready"`
	Available int32      `json:"available"`
	Updated   int32      `json:"updated"`
	// Unscheduled 应有但没调度上的（desired − current）；Misscheduled 跑在不该跑的节点上的
	Unscheduled  int32             `json:"unscheduled"`
	Misscheduled int32             `json:"misscheduled"`
	Strategy     DetailStrategy    `json:"strategy"`
	CreatedAt    string            `json:"createdAt"`
	Containers   []DetailContainer `json:"containers"`
	Pods         []DetailPod       `json:"pods"`
	// PodsCollection Pod 那一节这一轮采没采到（只看 Pod 那一类）
	PodsCollection ListCollection `json:"podsCollection"`
}

// JobDetail Job 抽屉
type JobDetail struct {
	Name      string     `json:"name"`
	Namespace string     `json:"namespace"`
	Owner     *DetailRef `json:"owner"` // 由哪个 CronJob 创建；手工创建为 null
	Result    JobResult  `json:"result"`
	StartTime *string    `json:"startTime"`
	EndTime   *string    `json:"finishTime"`
	// DurationSeconds 同清单：结束了是开始到结束，还在跑是开始到现在
	DurationSeconds *int64 `json:"durationSeconds"`
	// TypicalSeconds 同一个 CronJob 之前成功的几次用时的中位数（「平时多久」）；没有可比的为 null
	TypicalSeconds *int64            `json:"typicalSeconds"`
	Active         int32             `json:"active"`
	Succeeded      int32             `json:"succeeded"`
	Failed         int32             `json:"failed"`
	Completions    *int32            `json:"completions"`
	Parallelism    *int32            `json:"parallelism"`
	BackoffLimit   *int32            `json:"backoffLimit"`
	CreatedAt      string            `json:"createdAt"`
	Containers     []DetailContainer `json:"containers"`
	Pods           []DetailPod       `json:"pods"`
	// PodsCollection Pod 那一节这一轮采没采到（只看 Pod 那一类）
	PodsCollection ListCollection `json:"podsCollection"`
}

// CronJobRun CronJob 最近的一次运行（它创建的 Job）
type CronJobRun struct {
	Job             string    `json:"job"`
	StartTime       *string   `json:"startTime"`
	DurationSeconds *int64    `json:"durationSeconds"`
	Result          JobResult `json:"result"`
}

// CronJobDetail CronJob 抽屉
type CronJobDetail struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Schedule  string `json:"schedule"` // cron 原文
	Suspend   bool   `json:"suspend"`
	// ConcurrencyPolicy 上一次还没跑完时：allow（照跑）/ forbid（跳过这一次）/ replace（停掉上一次）
	ConcurrencyPolicy  string  `json:"concurrencyPolicy"`
	SuccessfulKeep     *int32  `json:"successfulKeep"`
	FailedKeep         *int32  `json:"failedKeep"`
	LastScheduleTime   *string `json:"lastScheduleTime"`
	LastSuccessfulTime *string `json:"lastSuccessfulTime"`
	// NextRunAt 下一次在什么时候跑；暂停了或表达式读不懂时为 null
	NextRunAt *string `json:"nextRunAt"`
	Active    int32   `json:"active"`
	// Runs 最近几次（集群里还留着的它创建的 Job，最新的在前）
	Runs []CronJobRun `json:"runs"`
	// RunsCollection 运行记录那一节这一轮采没采到（看 Job 那一类）：没采到时 runs 为空不代表没跑过
	RunsCollection ListCollection    `json:"runsCollection"`
	TypicalSeconds *int64            `json:"typicalSeconds"`
	CreatedAt      string            `json:"createdAt"`
	Containers     []DetailContainer `json:"containers"`
}

// PodDetailContainer Pod 里的一个容器：模板 + 现在的状态
type PodDetailContainer struct {
	DetailContainer
	State       string `json:"state"` // running / waiting / terminated
	StateReason string `json:"stateReason"`
	Ready       bool   `json:"ready"`
	Restarts    int32  `json:"restarts"`
	// LastTermination 上一次退出（被终止的原因与时间）；没退出过为 null
	LastTermination *PodTermination `json:"lastTermination"`
	Envs            []DetailEnv     `json:"envs"`
}

// PodTermination 容器上一次退出
type PodTermination struct {
	Reason string `json:"reason"`
	At     string `json:"at"`
}

// DetailEnv 环境变量：value 为字面值（无 workload.env.read 时被剥掉并标 valueHidden）；valueFrom 为引用（如 secret:name/key）
type DetailEnv struct {
	Name      string `json:"name"`
	Value     string `json:"value,omitempty"`
	ValueFrom string `json:"valueFrom,omitempty"`
	// Withheld 直接写着的是 AtlHyper 自己的凭据：值谁都不给看
	Withheld bool `json:"withheld,omitempty"`
}

// PodDetail Pod 抽屉
type PodDetail struct {
	Name         string      `json:"name"`
	Namespace    string      `json:"namespace"`
	Node         string      `json:"node"`
	PodIP        string      `json:"podIP"`
	HostIP       string      `json:"hostIP"`
	QoSClass     string      `json:"qosClass"`
	Phase        string      `json:"phase"`
	StatusLevel  StatusLevel `json:"statusLevel"`
	StatusReason string      `json:"statusReason"`
	Restarts     int32       `json:"restarts"`
	CreatedAt    string      `json:"createdAt"`
	// Owner 属于哪个工作负载（ReplicaSet 换成它的 Deployment）；没有为 null
	Owner      *DetailRef           `json:"owner"`
	Usage      PodUsage             `json:"usage"`
	Containers []PodDetailContainer `json:"containers"`
}
