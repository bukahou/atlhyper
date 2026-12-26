// action_plan_impact.go 批准前给人看的：依据、改动的影响、节点余量、自动伸缩与 Argo CD 的情况。

package model

// PlanEvidence 给一条改动当依据的判断（来源报告里证实了的那一条）
type PlanEvidence struct {
	Key       string `json:"key"` // 那条判断在报告里的标识；以前的报告没有，为空串
	Statement string `json:"statement"`
	Basis     string `json:"basis"`     // 查到了什么
	EntityKey string `json:"entityKey"` // 那条判断说的是哪个对象
}

// 放不放得下
const (
	FitsYes     = "yes"
	FitsNo      = "no"
	FitsUnknown = "unknown" // 节点的可分配量没采到
)

// PlanLimitBelowRequest 改完后上限低于申请（K8s 不接受，Agent 也会拒绝执行）；参数 key、request、limit
const PlanLimitBelowRequest = "plan.limit_below_request"

// PlanImpact 批准前看「会发生什么」：按现在的快照算，只给待批准的方案
type PlanImpact struct {
	// Recreate 会被替换的 Pod 个数（重启、换镜像、改资源、回滚）；Add / Remove 调副本数多出 / 少掉的
	Recreate int `json:"recreate"`
	Add      int `json:"add"`
	Remove   int `json:"remove"`
	// PodCPUMilli / PodMemoryBytes 改完后一个 Pod 申请的 CPU（毫核）与内存（字节）
	PodCPUMilli    int64 `json:"podCpuMilli"`
	PodMemoryBytes int64 `json:"podMemoryBytes"`
	// Need 要在现有空位上同时放下的新 Pod 个数：调大副本 = 多出的；Deployment 滚动更新 = 最多同时多出的个数（maxSurge）；
	// 先删后建（StatefulSet、DaemonSet、Deployment 的 Recreate）为 0，改看每个 Pod 在原节点上腾出旧的申请后放不放得下
	Need int `json:"need"`
	// Fits yes / no / unknown
	Fits string `json:"fits"`
	// Room 能放新 Pod 的节点（就绪、没封锁）现在空出的申请量，与按改完的 Pod 还能放几个（-1 = 改完的 Pod 什么都不申请）
	Room []PlanNodeRoom `json:"room"`
	// Short 先删后建时放不下的节点
	Short    []string `json:"short"`
	Warnings []Phrase `json:"warnings"`
}

// PlanNodeRoom 一个节点现在空出的申请量
type PlanNodeRoom struct {
	Node            string `json:"node"`
	CPUFreeMilli    int64  `json:"cpuFreeMilli"`
	MemoryFreeBytes int64  `json:"memoryFreeBytes"`
	Fits            int    `json:"fits"`
}

// PlanHPA 管这个对象的 HPA（快照里的现值）
type PlanHPA struct {
	Name            string `json:"name"`
	MinReplicas     int32  `json:"minReplicas"`
	MaxReplicas     int32  `json:"maxReplicas"`
	CurrentReplicas int32  `json:"currentReplicas"`
	DesiredReplicas int32  `json:"desiredReplicas"`
}

// PlanArgo 方案改的对象归 Argo CD 管（按应用的同步策略决定照常执行还是只给出 git 里该改的字段）
type PlanArgo struct {
	// App 应用（命名空间/名字；读不到应用时只有名字）
	App string `json:"app"`
	// PolicyKnown 读到了它的同步策略（读不到时不拦，页面提醒）
	PolicyKnown bool `json:"policyKnown"`
	AutoSync    bool `json:"autoSync"`
	SelfHeal    bool `json:"selfHeal"`
	// Blocked 开了自动同步或自动纠偏、这个改动又会改清单：很快会被改回（方案不执行，去 git 里改；资源页的操作只提醒）
	Blocked bool `json:"blocked"`
	// Reverted 没开自动同步与自动纠偏、这个改动会改清单：照常生效，但下次同步会改回 git 里的样子
	Reverted bool `json:"reverted"`
	// GitEdits 要让改动留下来，git 里该改的字段；不改清单的改动（重启）为空
	GitEdits []PlanGitEdit `json:"gitEdits"`
	// RepoURL / Path 清单在哪个仓库的哪个目录（读不到应用时为空）
	RepoURL string `json:"repoUrl"`
	Path    string `json:"path"`
}

// 批准了也不会执行的方案要人去哪里改（ActionPlan.ManualEdit）
const (
	PlanEditGit = "git" // 归开了自动同步或自动纠偏的 Argo CD 管：去 git 里改
	PlanEditHPA = "hpa" // 调副本数而对象归 HPA 管：去改 HPA 的最少 / 最多副本数
)

// PlanManualEdit 按归谁管写明要人去哪里改；批准了就会执行的为空串
func PlanManualEdit(argo *PlanArgo, hpa *PlanHPA) string {
	switch {
	case argo != nil && argo.Blocked:
		return PlanEditGit
	case hpa != nil:
		return PlanEditHPA
	}
	return ""
}

// PlanGitEdit git 里的一个字段改成什么（Field 是对象里的路径，容器按名字写成 containers[name=…]）
type PlanGitEdit struct {
	Field string `json:"field"`
	Value string `json:"value"`
}
