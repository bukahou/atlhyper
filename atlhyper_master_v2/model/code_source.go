package model

// code_source.go 服务的代码来源（设置 · 代码来源、服务详情的「代码来源」卡、AI 的 code_source）。
// 规则在 codelocate；这里只是接口的形状。依据、状态、提示、能不能读都是码，说法由页面按码取。

// 代码来源的状态（与 codelocate/source 的 State* 同值）
const (
	CodeStateFound   = "found"
	CodeStatePartial = "partial"
	CodeStateNone    = "none"
)

// 代码来源能不能读
const (
	CodeReadableOK                = "ok"                  // 公开，或私有且在可读名单里
	CodeReadablePrivateNotAllowed = "private_not_allowed" // 私有、不在可读名单里（MASTER_AI_GITHUB_PRIVATE_REPOS）
	CodeReadableUnknown           = "unknown"             // 确认不了（仓库不存在、私有且不在 GitHub 连接里、GitHub 暂时连不上）
	CodeReadableNotSupported      = "not_supported"       // 代码不在 GitHub（AtlHyper 现在只读 GitHub）
	CodeReadableNoGitHub          = "no_github"           // 没连 GitHub
	CodeReadableNoRepo            = "no_repo"             // 还不知道仓库
)

// 「按标准怎么补」的提示
const (
	CodeHintImageAnnotationMissing = "image_annotation_missing" // 镜像读到了，没有 org.opencontainers.image.source / revision
	CodeHintVCSAttributesMissing   = "vcs_attributes_missing"   // 应用没报 vcs.repository.url.full / vcs.ref.head.revision
	CodeHintImageNotReadable       = "image_not_readable"       // 镜像仓库读不了（要凭据、没有这个摘要、出错）
	CodeHintImagePending           = "image_pending"            // 镜像标注还没读到（链路里见过的服务，后台每分钟读一批）
	CodeHintImageNotWatched        = "image_not_watched"        // 镜像标注没读：这个服务最近 7 天没在链路里见过，后台只读见过的服务的镜像
	CodeHintContainerAmbiguous     = "container_ambiguous"      // Pod 里有几个容器，认不准哪个是这个服务的
	CodeHintRepoNotSupported       = "repo_not_supported"       // 仓库不在 GitHub
	CodeHintSourceAmbiguous        = "source_ambiguous"         // 同一来源给了几个不同的仓库，没用
	CodeHintNoPods                 = "no_pods"                  // 现在认不到这个服务的 Pod（闲着、副本为 0、不在 K8s 里）
)

// 一项证据的状态
const (
	CodeEvidenceFound        = "found"        // 给了
	CodeEvidenceAbsent       = "absent"       // 没给
	CodeEvidenceUnknown      = "unknown"      // 不知道（旧版 Agent、体检还没查完、镜像还没读）
	CodeEvidenceAmbiguous    = "ambiguous"    // 给了几个不同的
	CodeEvidenceNotReadable  = "not_readable" // 镜像仓库读不了
	CodeEvidenceNoAnnotation = "no_annotation"
)

// 镜像标注读得怎样（Pod 一行）：imagemeta 的读的结果，另加 not_read（还没读）、no_digest（容器状态里没有摘要）
const (
	CodeImageMetaNotRead  = "not_read"
	CodeImageMetaNoDigest = "no_digest"
)

// CodeSourceList 一个集群的服务的代码来源（缺来源的在前）
type CodeSourceList struct {
	Data    []ServiceCodeSource `json:"data"`
	Summary CodeSourceSummary   `json:"summary"`
}

// CodeSourceSummary 一览的汇总
type CodeSourceSummary struct {
	Services  int `json:"services"`
	Found     int `json:"found"`
	Partial   int `json:"partial"`
	None      int `json:"none"`
	Conflicts int `json:"conflicts"`
}

// ServiceCodeSource 一个服务（命名空间，服务名，环境）的代码来源
type ServiceCodeSource struct {
	Namespace   string `json:"namespace"`
	Service     string `json:"service"`
	Environment string `json:"environment"`
	// Seen 最近 7 天在这个集群里见过（false = 只有登记）
	Seen bool `json:"seen"`
	// State found / partial / none；Missing ⊂ {repo, revision}
	State   string   `json:"state"`
	Missing []string `json:"missing"`
	// Repo owner/name（GitHub）；仓库不在 GitHub 时为空、RepoURL 有值；RepoBasis 靠什么认出来的（image / resource / registration）
	Repo      string `json:"repo"`
	RepoURL   string `json:"repoUrl"`
	RepoHost  string `json:"repoHost"`
	RepoBasis string `json:"repoBasis"`
	// Subdir 仓库里的子目录（只来自登记）
	Subdir   string   `json:"subdir"`
	Readable string   `json:"readable"`
	Live     CodeLive `json:"live"`
	// Registration 这个服务用的登记；没有为 null
	Registration *CodeRegistrationView `json:"registration"`
	// Conflict 登记与自动发现的仓库不一致（用的是自动发现的）；没有为 null
	Conflict *CodeSourceConflict `json:"conflict"`
	Hints    []string            `json:"hints"`
}

// CodeLive 线上跑的是哪几个提交（认到的 Pod 里）
type CodeLive struct {
	// Pods 认到的 Pod 数；Rolling 这些 Pod 里有两个以上不同的提交（滚动发布中）
	Pods      int                `json:"pods"`
	Rolling   bool               `json:"rolling"`
	Revisions []CodeLiveRevision `json:"revisions"`
}

// CodeLiveRevision 一个提交与跑它的 Pod 数
type CodeLiveRevision struct {
	Revision string `json:"revision"`
	Short    string `json:"short"`
	Pods     int    `json:"pods"`
	Basis    string `json:"basis"` // image / resource / version
}

// CodeRegistrationView 一条登记
type CodeRegistrationView struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// Environment null = 各环境都算；"" = 只对没报环境的
	Environment *string `json:"environment"`
	Repo        string  `json:"repo"`
	Subdir      string  `json:"subdir"`
	UpdatedAt   string  `json:"updatedAt"`
}

// CodeSourceConflict 登记与自动发现的仓库不一致
type CodeSourceConflict struct {
	Discovered CodeRepoClaim `json:"discovered"`
	Registered CodeRepoClaim `json:"registered"`
}

// CodeRepoClaim 一方说的仓库
type CodeRepoClaim struct {
	Repo    string `json:"repo"`
	RepoURL string `json:"repoUrl"`
	Basis   string `json:"basis"`
}

// ServiceCodeSourceDetail 一个服务的代码来源，多 Pod、证据与版本历史
type ServiceCodeSourceDetail struct {
	// Source 与一览里同一行
	Source ServiceCodeSource `json:"source"`
	// K8sNamespace / Workload 按服务名对应规则认到的落点（Workload = 类型/名字）；认不出为空
	K8sNamespace string               `json:"k8sNamespace"`
	Workload     string               `json:"workload"`
	Pods         []CodeSourcePod      `json:"pods"`
	Evidence     []CodeSourceEvidence `json:"evidence"`
	// History 落点工作负载跑过的镜像（最后看到的在前，最多 CodeHistoryLimit 条）
	History []CodeRevisionHistory `json:"history"`
}

// CodeHistoryLimit 版本历史最多列几条
const CodeHistoryLimit = 10

// CodeSourcePod 一个 Pod 的应用容器与它的提交
type CodeSourcePod struct {
	Pod          string `json:"pod"`
	K8sNamespace string `json:"k8sNamespace"`
	Workload     string `json:"workload"`
	// Container 认到的应用容器（认不准时为空，Containers 列出全部）；ContainerBasis data / single / annotation
	Container      string   `json:"container"`
	ContainerBasis string   `json:"containerBasis"`
	Containers     []string `json:"containers"`
	Image          string   `json:"image"`
	Digest         string   `json:"digest"`
	Platform       string   `json:"platform"`
	Revision       string   `json:"revision"`
	RevisionBasis  string   `json:"revisionBasis"`
	ImageMeta      string   `json:"imageMeta"`
}

// CodeSourceEvidence 一条发现路给了什么
type CodeSourceEvidence struct {
	Kind   string `json:"kind"` // image / resource / version / registration
	Status string `json:"status"`
	// Repos / Revisions 这一路给的仓库地址（规范化，不带账号密码）与提交
	Repos     []string `json:"repos"`
	Revisions []string `json:"revisions"`
}

// CodeRevisionHistory 工作负载跑过的一个镜像
type CodeRevisionHistory struct {
	Container     string `json:"container"`
	Digest        string `json:"digest"`
	Image         string `json:"image"`
	Revision      string `json:"revision"`
	RevisionBasis string `json:"revisionBasis"`
	FirstSeen     string `json:"firstSeen"`
	LastSeen      string `json:"lastSeen"`
}

// CodeRegistrationResult 登记写完的结果：写进去的几条与警告（照存了，但要人看一眼的）
type CodeRegistrationResult struct {
	Items    []CodeRegistrationView    `json:"items"`
	Warnings []CodeRegistrationWarning `json:"warnings"`
}

// 登记的警告
const (
	CodeWarnPrivateNotAllowed     = "private_not_allowed"     // 私有、不在可读名单里：存了，代码读不了
	CodeWarnRepoUnknown           = "repo_unknown"            // 确认不了仓库能不能读
	CodeWarnDiffersFromDiscovered = "differs_from_discovered" // 与自动发现的仓库不同：存了，用的仍是自动发现的
)

// CodeRegistrationWarning 第几项的警告
type CodeRegistrationWarning struct {
	Index int    `json:"index"`
	Code  string `json:"code"`
}
