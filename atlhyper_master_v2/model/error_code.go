package model

import "AtlHyper/atlhyper_master_v2/codeframe"

// error_code.go 一种错误的代码位置与新旧判断（错误详情「出错的位置」的第二层、「新引入还是旧问题」卡），
// 代码片段、一个提交改了什么、一个文件或目录的修改历史。规则在 codelocate；这里只是接口的形状，码由页面按码取说法。

// 靠什么定位的（按顺序试：调用栈 → 日志记的源码位置 → 段上的 code.* → 按路由搜代码 → 定位不到）
const (
	CodeMethodStack       = "stack"
	CodeMethodLogLocation = "log_location"
	CodeMethodSpanCode    = "span_code"
	CodeMethodSearch      = "search"
	CodeMethodNone        = "none"
)

// 能定位到什么程度
const (
	CodePrecisionLine       = "line"
	CodePrecisionFunction   = "function"
	CodePrecisionCandidates = "candidates"
	CodePrecisionNone       = "none"
)

// 定位的原因码（为什么退到下一步、为什么定位不到）
const (
	CodeLocNoStack            = "no_stack"              // 样例里没有调用栈
	CodeLocStackUnrecognized  = "stack_unrecognized"    // 有调用栈但格式认不出
	CodeLocNoOwnFrame         = "no_own_frame"          // 调用栈里没有一帧在这个服务的仓库里
	CodeLocNoLogLocation      = "no_log_location"       // 日志没带源码位置
	CodeLocNoSpanCode         = "no_span_code"          // 出错那一段没带 code.*
	CodeLocNoCodeSource       = "no_code_source"        // 不知道这个服务的仓库
	CodeLocRepoNotReadable    = "repo_not_readable"     // 仓库读不了（私有且不在可读名单里、不在 GitHub、没连 GitHub）
	CodeLocRevisionUnknown    = "revision_unknown"      // 不知道出错的 Pod 跑的是哪个提交
	CodeLocNotInRepo          = "not_in_repo"           // 记下的文件在线上那个提交里找不到
	CodeLocTreeTruncated      = "tree_truncated"        // 目录树太大，GitHub 没给全（逐个试读过）
	CodeLocNoRoute            = "no_route"              // 出错那一段没有路由（http.route），没法按路由搜
	CodeLocSearchNoMatch      = "search_no_match"       // 按路由搜不到（或搜到的不在线上那个提交里）
	CodeLocSearchOnlyTests    = "search_only_tests"     // 按路由搜到的都是测试文件（不当成候选）
	CodeLocSearchRateLimited  = "search_rate_limited"   // 代码搜索限流中（每分钟 10 次）
	CodeLocGitHubRateLimited  = "github_rate_limited"   // GitHub 限流中
	CodeLocGitHubFailed       = "github_failed"         // 调 GitHub 没成功
	CodeLocCallBudgetExceeded = "call_budget_exhausted" // 这一次打开调 GitHub 的次数用完了
	CodeLocContentHidden      = "content_hidden"        // 没有 traces.read：调用栈与样例看不到
	CodeLocNoSamples          = "no_samples"            // 这段时间里没有样例
	// CodeLocSampleRevisionUnknown 认不出出错的样例跑的是哪个提交（Pod 已换掉、版本历史里认不出），按服务现在线上的提交定位
	CodeLocSampleRevisionUnknown = "sample_revision_unknown"
	// CodeLocOnlyGenerated 对到的只有生成的代码（文件头带公认的标记），没当成出错的地方
	CodeLocOnlyGenerated = "only_generated"
	// CodeLocGeneratedUnchecked 有文件没读到文件头，没判是不是生成的代码，按自己的代码算
	CodeLocGeneratedUnchecked = "generated_unchecked"
)

// ErrorFrameGenerated 帧在这个服务的仓库里、但文件是生成的（class 的取值，另两种见 codeframe.Own / Lib）
const ErrorFrameGenerated = "generated"

// 出错的样例跑的是哪个提交、怎么认出来的（CodeSourceRef.SampleRevision）
const (
	CodeSampleRevPod     = "pod"     // 样例的 Pod 还在：它跑的提交
	CodeSampleRevHistory = "history" // Pod 已经换掉：样例那一刻版本历史里在线的只有这一个
	CodeSampleRevVersion = "version" // 样例那一刻几个版本同时在线（滚动发布中）：按样例的 service.version 与镜像标签认出
	CodeSampleRevUnknown = "unknown" // 都认不出：退回服务现在线上的提交（行号可能对不上）
)

// 一帧对得怎样
const (
	CodeMatchExact     = "exact"
	CodeMatchAmbiguous = "ambiguous"
	CodeMatchNotFound  = "not_found"
	CodeMatchSkipped   = "skipped" // 没有去对（没有代码来源、库的路径、不在最上面 20 帧里）
)

// ErrorCodeView GET /api/v2/errors/{fingerprint}/code
type ErrorCodeView struct {
	Source        CodeSourceRef     `json:"source"`
	Method        string            `json:"method"`
	Precision     string            `json:"precision"`
	Reasons       []string          `json:"reasons"`
	Frames        []ErrorCodeFrame  `json:"frames"`
	Primary       *ErrorCodePrimary `json:"primary"`
	Candidates    []CodeCandidate   `json:"candidates"`
	TreeTruncated bool              `json:"treeTruncated"`
	// Sample 用的是哪一条样例（Pod 与时刻；拿不到为空）
	SamplePod string     `json:"samplePod"`
	SampleAt  string     `json:"sampleAt"`
	Origin    CodeOrigin `json:"origin"`
	// CallPath 先列哪几层、收起几层（归属按 Frames 的 class，出错的那一层按 Primary）
	CallPath codeframe.CallPath `json:"callPath"`
	// Headline 结论一句是哪一种；Timeline 来龙去脉的几个时刻（按先后）
	Headline ErrorCodeHeadline `json:"headline"`
	Timeline []ErrorCodeMoment `json:"timeline"`
	// ReleasesBeforeEpisode 这一回开始之前最近的发布里、不在 Origin.ReleasesBefore 里的（老错误又出现时，第一次出现之前的发布已经很旧）
	ReleasesBeforeEpisode []CodeReleaseNear `json:"releasesBeforeEpisode"`
}

// 结论一句是哪一种（ErrorCodeHeadline.Kind）
const (
	CodeHeadIntroduced        = "introduced"          // 新引入：随哪次发布带进来、隔了多久见 Origin
	CodeHeadIntroducedLate    = "introduced_late"     // 早先引入：也是那次发布带进来的，上线很久以后才第一次出错（判断仍是 introduced）
	CodeHeadErrorBeforeChange = "error_before_change" // 旧问题：改这几行的提交上线之前就有这种错误
	CodeHeadCodeUnchanged     = "code_unchanged"      // 旧问题：有发布记录以来这几行没改过
	CodeHeadUndecided         = "undecided"           // 定位到了，说不清新旧（原因见 Origin.Reasons）
	CodeHeadNotLocated        = "not_located"         // 没定位到具体哪一行（原因见 Reasons，怎么才能有见 Fix）
)

// 没定位到时怎么才能有（ErrorCodeHeadline.Fix）
const (
	CodeFixPickRange       = "pick_range"       // 这段时间里没有样例：换一段有出错的时间
	CodeFixRegisterSource  = "register_source"  // 登记这个服务的仓库
	CodeFixAllowRepo       = "allow_repo"       // 让仓库可读
	CodeFixLabelImage      = "label_image"      // 让镜像写明是哪个提交
	CodeFixRetryLater      = "retry_later"      // GitHub 限流或出错：稍后再看
	CodeFixRecordException = "record_exception" // 让应用把异常（带调用栈）记进链路
	CodeFixStackFormat     = "stack_format"     // 有调用栈但格式认不出：用语言运行时的标准写法
	CodeFixNone            = ""                 // 没有能做的（如栈里全是库、只有生成的代码），或已经定位到
)

// ErrorCodeHeadline 结论一句
type ErrorCodeHeadline struct {
	Kind string `json:"kind"`
	// UnchangedSeconds 旧问题时：这几行最后的改动距现在多久（秒）；其余为 null
	UnchangedSeconds *int64 `json:"unchangedSeconds"`
	Fix              string `json:"fix"`
}

// 来龙去脉里的时刻（ErrorCodeMoment.Kind）
const (
	CodeMomentChanged   = "changed"    // 这几行最后的改动
	CodeMomentLive      = "live"       // 随发布开始运行（第一次看到新版本的 Pod 在跑，比发布记录里开始变更的时刻晚一点）
	CodeMomentFirstSeen = "first_seen" // 第一次出错
	CodeMomentEpisode   = "episode"    // 这一回开始（第一回就是第一次出错，不另列）
)

// ErrorCodeMoment 来龙去脉里的一个时刻
type ErrorCodeMoment struct {
	Kind string `json:"kind"`
	At   string `json:"at"`
	// Before 真正的时刻早于 At（有发布记录之前就在运行、第一次出错比保留期还老）
	Before bool `json:"before"`
	// GapSeconds 到下一个时刻隔了多久（秒）：只在开始运行 → 第一次出错这一段给，其余为 null
	GapSeconds *int64 `json:"gapSeconds"`
}

// CodeSourceRef 用的是哪个仓库与提交、各靠什么认出来的
type CodeSourceRef struct {
	Repo          string `json:"repo"`
	Revision      string `json:"revision"` // 完整提交号（解析过的）；不知道为空
	Short         string `json:"short"`
	RepoBasis     string `json:"repoBasis"`
	RevisionBasis string `json:"revisionBasis"` // image / resource / version（同代码来源）
	// SampleRevision 出错的样例跑的是哪个提交、怎么认出来的（CodeSampleRev*）；没有提交时为空串
	SampleRevision string `json:"sampleRevision"`
	Private        bool   `json:"private"`
}

// ErrorCodeFrame 一帧（前五项与错误详情的 ErrorStackFrame 同义；class 改按「在不在这个服务的仓库里」判，在仓库里但文件是生成的为 generated）
type ErrorCodeFrame struct {
	Index      int      `json:"index"`
	Function   string   `json:"function"`
	File       string   `json:"file"`
	Line       int      `json:"line"`
	Class      string   `json:"class"`
	RepoPath   string   `json:"repoPath"`
	Match      string   `json:"match"`
	Candidates []string `json:"candidates"`
	URL        string   `json:"url"`
}

// ErrorCodePrimary 主位置：从出错那一帧往外第一帧自己的代码（或日志 / 段上记的源码位置）
type ErrorCodePrimary struct {
	FrameIndex int    `json:"frameIndex"` // 不是调用栈里的帧时为 -1
	RepoPath   string `json:"repoPath"`
	Line       int    `json:"line"` // 只到函数时为 0
	Function   string `json:"function"`
	URL        string `json:"url"`
}

// CodeCandidate 候选位置（只到函数、按路由搜到的、几处一样长的）
type CodeCandidate struct {
	RepoPath string `json:"repoPath"`
	Line     int    `json:"line"`
	Via      string `json:"via"` // stack / span_code / search
	URL      string `json:"url"`
}

// CodeOrigin 新引入还是旧问题（规则在 codelocate/origin/verdict.go）
type CodeOrigin struct {
	Verdict        string            `json:"verdict"` // introduced / preexisting / unknown
	Reasons        []string          `json:"reasons"`
	Lines          []CodeLineRange   `json:"lines"`
	LastChange     *CodeCommitRef    `json:"lastChange"`
	LiveSince      *CodeLiveSince    `json:"liveSince"`
	FirstSeen      *CodeFirstSeen    `json:"firstSeen"`
	ReleasesBefore []CodeReleaseNear `json:"releasesBefore"`
	// GapSeconds 改动上线到这种错误第一次出现隔了多久（秒）；说不清时为 null
	GapSeconds *int64 `json:"gapSeconds"`
}

// CodeLineRange 看的那几行（一帧一段）
type CodeLineRange struct {
	FrameIndex int    `json:"frameIndex"`
	Path       string `json:"path"`
	From       int    `json:"from"`
	To         int    `json:"to"`
}

// CodeCommitRef 一个提交
type CodeCommitRef struct {
	SHA    string `json:"sha"`
	Short  string `json:"short"`
	Title  string `json:"title"`
	Author string `json:"author"`
	At     string `json:"at"`
	URL    string `json:"url"`
	// FrameIndex 改的是哪一帧的那几行（lastChange 才有；其余为 -1）
	FrameIndex int `json:"frameIndex"`
}

// CodeLiveSince 改动什么时候上线（At = 第一次看到新版本的 Pod 在跑的时刻，比发布记录里开始变更的时刻晚一点）：history = 版本历史里第一个包含它的发布；before_history = 有记录的最早一次发布就包含它；not_in_history；unknown
type CodeLiveSince struct {
	At          string `json:"at"`
	Revision    string `json:"revision"`
	Basis       string `json:"basis"`
	HistoryFrom string `json:"historyFrom"`
}

// CodeFirstSeen 这种错误第一次出现：error_group = 错误分组记的；retention_floor = 比保留期还老，真正的只会更早
type CodeFirstSeen struct {
	At    string `json:"at"`
	Basis string `json:"basis"`
}

// CodeReleaseNear 第一次出现之前最近的一次发布带进来的改动（旁证，不改结论）
type CodeReleaseNear struct {
	At                string   `json:"at"`
	Workload          string   `json:"workload"`
	FromRevision      string   `json:"fromRevision"`
	ToRevision        string   `json:"toRevision"`
	Compared          bool     `json:"compared"`
	Commits           int      `json:"commits"`
	TouchedStackFiles []string `json:"touchedStackFiles"`
}

// CodeSnippet GET /api/v2/code/snippet
type CodeSnippet struct {
	Repo       string   `json:"repo"`
	Revision   string   `json:"revision"`
	Path       string   `json:"path"`
	StartLine  int      `json:"startLine"`
	Highlight  int      `json:"highlight"`
	Lines      []string `json:"lines"`
	TotalLines int      `json:"totalLines"`
	URL        string   `json:"url"`
	Redacted   bool     `json:"redacted"`
	// Withheld 不给内容的原因：credential_file（凭据类文件）；给了为空串
	Withheld string `json:"withheld"`
}

// CodeCommitDetail GET /api/v2/code/commits/{sha}
type CodeCommitDetail struct {
	Repo           string           `json:"repo"`
	SHA            string           `json:"sha"`
	Short          string           `json:"short"`
	Title          string           `json:"title"`
	Message        string           `json:"message"`
	MessageClipped bool             `json:"messageClipped"`
	Author         string           `json:"author"`
	At             string           `json:"at"`
	URL            string           `json:"url"`
	Files          []CodeCommitFile `json:"files"`
	FilesShown     int              `json:"filesShown"`
	// FilesTotal 这个提交改了几个文件；GitHub 分页了（超过一页）时为 null
	FilesTotal *int `json:"filesTotal"`
}

// CodeCommitFile 一个提交改了的一个文件
type CodeCommitFile struct {
	Path         string `json:"path"`
	PreviousPath string `json:"previousPath"`
	Status       string `json:"status"`
	Additions    int    `json:"additions"`
	Deletions    int    `json:"deletions"`
	Patch        string `json:"patch"`
	PatchClipped bool   `json:"patchClipped"`
	Redacted     bool   `json:"redacted"`
	Withheld     string `json:"withheld"`
}

// CodePathHistory GET /api/v2/code/history
type CodePathHistory struct {
	Repo     string           `json:"repo"`
	Revision string           `json:"revision"`
	Path     string           `json:"path"`
	Items    []CodePathCommit `json:"items"`
}

// CodePathCommit 改了这个文件或目录的一个提交，带它随哪次发布上线（版本历史里第一个包含它的；查不到为空）
type CodePathCommit struct {
	SHA          string `json:"sha"`
	Short        string `json:"short"`
	Title        string `json:"title"`
	Author       string `json:"author"`
	At           string `json:"at"`
	URL          string `json:"url"`
	LiveAt       string `json:"liveAt"`
	LiveRevision string `json:"liveRevision"`
	// LiveBasis history = 版本历史里相邻两次发布之间带进来的；before_history = 早于有记录的最早一次发布；unknown = 说不清
	LiveBasis string `json:"liveBasis"`
}
