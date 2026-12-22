// atlhyper_master_v2/model/postmortem.go
// 复盘（A4）：事件恢复后，四个时间 + 发生了什么、影响、根因、怎么恢复的、可以更好的、后续要做的
package model

import (
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"time"
)

// 复盘的状态
const (
	PostmortemNone      = "none"      // 要复盘，还没有稿
	PostmortemDraft     = "draft"     // 有稿，等处理人确认
	PostmortemConfirmed = "confirmed" // 已确认
	PostmortemSkipped   = "skipped"   // 这次不需要复盘
)

// PostmortemRequiredFor 默认要复盘的严重度（其余默认标「不需要」，可以改）
var PostmortemRequiredFor = []string{severity.Critical, severity.High}

// PostmortemRequired 这一起默认要不要复盘：看严重度；planned = 现在按计划内的中断算，不管多严重都不需要
func PostmortemRequired(sev string, planned bool) bool {
	return !planned && slices.Contains(PostmortemRequiredFor, sev)
}

// 很快自己恢复的事件不自动起草复盘：累计异常不到 PostmortemQuickRecoverySeconds、没人认领过、没执行过方案、不是因为对象被删而恢复的，
// 进入恢复观察时 AtlHyper 把复盘标成「不需要」并记下原因码（人仍可以起草）
const PostmortemQuickRecoverySeconds = 5 * 60

// AtlHyper 自己把复盘标成「不需要」的原因码（Postmortem.autoSkipped.reason）
const (
	PostmortemSkipShortSelfRecovered = "short_self_recovered"
	// PostmortemSkipCoGroupRepresentative 同一组已有代表的复盘：这一起是组员（不是代表），复盘在代表那一起
	PostmortemSkipCoGroupRepresentative = "cogroup_representative"
	// PostmortemSkipExpected 计划内的中断不需要复盘；不存库，按事件现在是不是计划内的给
	PostmortemSkipExpected = "expected"
)

// PostmortemAutoSkip AtlHyper 自己把复盘标成「不需要」：原因码与这个原因按的门槛（秒；没有门槛的原因为 0）
type PostmortemAutoSkip struct {
	Reason       string `json:"reason"`
	LimitSeconds int    `json:"limitSeconds"`
}

// PostmortemAutoSkipOf 按原因码组装：很快自己恢复的带累计异常的门槛（读出时取当前的常量），其余原因门槛为 0
func PostmortemAutoSkipOf(reason string) *PostmortemAutoSkip {
	out := &PostmortemAutoSkip{Reason: reason}
	if reason == PostmortemSkipShortSelfRecovered {
		out.LimitSeconds = PostmortemQuickRecoverySeconds
	}
	return out
}

// PostmortemPendingStatuses 复盘「还没完成」的状态（事件列表「等复盘」筛选用）
var PostmortemPendingStatuses = []string{PostmortemNone, PostmortemDraft}

// PostmortemDefaultStatus 还没有复盘记录时的状态：要复盘的是「还没有稿」，其余是「不需要」
func PostmortemDefaultStatus(sev string, planned bool) string {
	if PostmortemRequired(sev, planned) {
		return PostmortemNone
	}
	return PostmortemSkipped
}

// DraftedPostmortem 大模型交上来的稿
type DraftedPostmortem struct {
	Sections    PostmortemSections
	ActionItems []PostmortemActionItem
	Model       string
	// EvidenceAt 按几点的情况写的（开始取材料的时刻）；ReportID 依据哪一份调查报告，没有为 0
	EvidenceAt time.Time
	ReportID   int64
}

// 后续事项能链接到的地方（允许名单）
const PostmortemLinkAlertCondition = "alert_condition"

var postmortemLinkKinds = []string{PostmortemLinkAlertCondition}

// 长度上限（人写和模型写都按它；超了退回）
const (
	MaxPostmortemText  = 2000
	MaxPostmortemItems = 10
	maxPostmortemItem  = 300
)

var (
	ErrPostmortemInvalid  = errors.New("复盘内容不合格")
	ErrPostmortemNotFound = errors.New("没有这起事件")
	ErrPostmortemState    = errors.New("事件还没恢复，或复盘已确认")
	ErrPostmortemDrafting = errors.New("正在起草")
	// ErrPostmortemEdited 现在的稿有人写过或改过：重新起草会换掉整篇正文，要先确认
	ErrPostmortemEdited     = errors.New("这份稿有人改过，重新起草会换掉")
	ErrPostmortemNoDrafting = errors.New("起草没有接上")
)

// PostmortemTimes 四个时间（秒）；算不出的为 null（如没发出过通知、没人认领、还没恢复）
type PostmortemTimes struct {
	// DetectSeconds 发现：第一条异常 → 开立
	DetectSeconds *int64 `json:"detectSeconds"`
	// NotifySeconds 通知：开立 → 第一次发出通知
	NotifySeconds *int64 `json:"notifySeconds"`
	// AckSeconds 接手：第一次发出通知 → 第一次认领（没人认领时取第一次有人批准方案）
	AckSeconds *int64 `json:"ackSeconds"`
	// RecoverSeconds 恢复：开立 → 风险回落（事件时长的终点；进入恢复观察还要再晚一个保持期）
	RecoverSeconds *int64 `json:"recoverSeconds"`
	// LostClosedAt 事件因失联（主体长时间没有数据）而关闭的时刻（UTC 的 RFC 3339）：这时 RecoverSeconds 为 null，实际何时恢复不知道；
	// 其余为 null
	LostClosedAt *string `json:"lostClosedAt"`
}

// PostmortemSections 正文
type PostmortemSections struct {
	Summary      string   `json:"summary" jsonschema:"发生了什么：按时间顺序两三句"`
	Impact       string   `json:"impact" jsonschema:"影响：哪些服务、多少请求或用户、持续多久（只写有依据的数字）"`
	RootCause    string   `json:"rootCause" jsonschema:"根因：一句话结论加依据；拿不准就写还不确定"`
	Recovery     string   `json:"recovery" jsonschema:"怎么恢复的：谁做了什么、方案的结果，还是自己恢复的；还在恢复观察的写到目前为止的情况，因失联关闭的写不知道是否恢复"`
	Improvements []string `json:"improvements" jsonschema:"可以更好的：发现、通知、处理上各有什么可以改进"`
}

// PostmortemLink 后续事项链接到的地方
type PostmortemLink struct {
	Kind string `json:"kind"` // alert_condition
	Ref  string `json:"ref"`
}

// PostmortemActionItem 后续要做的一条
type PostmortemActionItem struct {
	Text        string          `json:"text"`
	OwnerUserID *int64          `json:"ownerUserId"` // 谁负责；没人为 null
	OwnerName   string          `json:"ownerName"`   // 后端按 ownerUserId 补
	Link        *PostmortemLink `json:"link"`
}

// PostmortemDraftSource 稿是怎么来的
type PostmortemDraftSource struct {
	Model string `json:"model"`
	At    string `json:"at"`
	// EvidenceAt 按几点的情况写的（改版前起草的没记，与 At 相同）；ReportID 依据哪一份调查报告，没有或没记为 0
	EvidenceAt string `json:"evidenceAt"`
	ReportID   int64  `json:"reportId"`
}

// 草稿之后事件又有了什么（Postmortem.DraftStaleBy）
const (
	PostmortemStaleInvestigation = "new_investigation" // 又有了新的调查
	PostmortemStaleRecurred      = "recurred"          // 又复发了
)

// Postmortem 一起事件的复盘
type Postmortem struct {
	IncidentID string `json:"incidentId"`
	ClusterID  string `json:"clusterId"`
	Status     string `json:"status"`
	// Required 默认要不要复盘：看严重度，计划内的中断不需要（业务参数由后端给）
	Required bool `json:"required"`
	// Ready 事件已经恢复（恢复观察或已关闭）：这之后才能起草、确认、标不需要
	Ready       bool                   `json:"ready"`
	Times       PostmortemTimes        `json:"times"`
	Sections    PostmortemSections     `json:"sections"`
	ActionItems []PostmortemActionItem `json:"actionItems"`
	// DraftedBy 大模型起草的来源；人从空白写起为 null
	DraftedBy *PostmortemDraftSource `json:"draftedBy"`
	// DraftStale 起草之后又有了新的调查或又复发了，稿子可能过时（只对待确认的稿）
	DraftStale bool `json:"draftStale"`
	// DraftStaleBy 过时的原因（PostmortemStale*，可以两样都有）；没过时为空数组
	DraftStaleBy []string `json:"draftStaleBy"`
	// Edited 现在的正文有人写过或改过：重新起草要先确认（会换掉整篇正文）
	Edited bool `json:"edited"`
	// Drafting 正在起草（前端据此轮询）；DraftError 上一次起草失败的原因代码（ai.ErrorCode，与 AI 接口同一套），没有为空串
	Drafting    bool   `json:"drafting"`
	DraftError  string `json:"draftError"`
	ConfirmedBy string `json:"confirmedBy"`
	ConfirmedAt string `json:"confirmedAt"`
	UpdatedAt   string `json:"updatedAt"`
	// GroupedWith 这一起与另几起归成了一组、它不是代表：复盘在代表那一起（事件号）；其余为空串。
	// 只自动起草代表的，人仍可以在这一起起草
	GroupedWith string `json:"groupedWith"`
	// GroupKind GroupedWith 不为空时是哪一种组（CoGroupKind*，页面按它写那一句）；其余为空串
	GroupKind string `json:"groupKind"`
	// LinkedTo 这一起按依赖路径归到了源头下：复盘在源头那一起（事件号）；其余为空串。只自动起草源头的，人仍可以在这一起起草
	LinkedTo string `json:"linkedTo"`
	// AutoSkipped 复盘是 AtlHyper 自己标的「不需要」：原因码与门槛；人标的、其余状态为 null
	AutoSkipped *PostmortemAutoSkip `json:"autoSkipped"`
}

// PostmortemUpdate 改正文与后续事项（不改状态）
type PostmortemUpdate struct {
	Sections    *PostmortemSections    `json:"sections"`
	ActionItems []PostmortemActionItem `json:"actionItems"`
}

// Validate 长度、条数与链接的允许名单
func (u PostmortemUpdate) Validate() error {
	if u.Sections == nil {
		return fmt.Errorf("%w：缺少 sections", ErrPostmortemInvalid)
	}
	if err := u.Sections.Validate(); err != nil {
		return err
	}
	return ValidateActionItems(u.ActionItems)
}

// Validate 正文各段的长度与条数
func (s PostmortemSections) Validate() error {
	for name, text := range map[string]string{"summary": s.Summary, "impact": s.Impact, "rootCause": s.RootCause, "recovery": s.Recovery} {
		if utf8.RuneCountInString(text) > MaxPostmortemText {
			return fmt.Errorf("%w：%s 超过 %d 字", ErrPostmortemInvalid, name, MaxPostmortemText)
		}
	}
	if len(s.Improvements) > MaxPostmortemItems {
		return fmt.Errorf("%w：可以更好的最多 %d 条", ErrPostmortemInvalid, MaxPostmortemItems)
	}
	for i, t := range s.Improvements {
		if n := utf8.RuneCountInString(t); n == 0 || n > maxPostmortemItem {
			return fmt.Errorf("%w：improvements[%d] 要 1–%d 字", ErrPostmortemInvalid, i, maxPostmortemItem)
		}
	}
	return nil
}

// ValidateActionItems 后续事项的条数、长度与链接
func ValidateActionItems(items []PostmortemActionItem) error {
	if len(items) > MaxPostmortemItems {
		return fmt.Errorf("%w：后续事项最多 %d 条", ErrPostmortemInvalid, MaxPostmortemItems)
	}
	for i, it := range items {
		if n := utf8.RuneCountInString(it.Text); n == 0 || n > maxPostmortemItem {
			return fmt.Errorf("%w：actionItems[%d].text 要 1–%d 字", ErrPostmortemInvalid, i, maxPostmortemItem)
		}
		if it.Link != nil && (!slices.Contains(postmortemLinkKinds, it.Link.Kind) || it.Link.Ref == "") {
			return fmt.Errorf("%w：actionItems[%d].link 不合格", ErrPostmortemInvalid, i)
		}
	}
	return nil
}
