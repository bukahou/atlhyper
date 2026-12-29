package model

import (
	"fmt"
	"slices"
)

// 业务参数：校验、列表里的可选项与说明都用这一组，页面不另写一份
const (
	// DefaultApplicantRole 批准时默认给的等级
	DefaultApplicantRole = 1
	// ApplicationExpiresInDays 申请放了这么多天没处理就自动清掉（没通过的留着，直到有人删）
	ApplicationExpiresInDays = 30
)

// ApplicantRoles 批准、预先批准时可以给的等级，从低到高。不给 0 级：和没登录看到的一样，等于没批准
func ApplicantRoles() []int { return []int{1, 2, 3} }

// ValidApplicantRole 可不可以给这个等级
func ValidApplicantRole(role int) bool { return slices.Contains(ApplicantRoles(), role) }

// ApplicantState 还没进得来的人在哪一步
type ApplicantState string

const (
	ApplicantWaiting  ApplicantState = "waiting"  // 等批准
	ApplicantRejected ApplicantState = "rejected" // 没有通过
)

// ApplicantView 成员页「待批准」的一行
type ApplicantView struct {
	ID int64 `json:"id"`
	// Name 怎么称呼（带上游名）：名字是他自己在上游填的，没有核实过
	Name  string `json:"name"`
	Email string `json:"email"`
	// EmailVerified 上游说这个邮箱验证过没有
	EmailVerified bool   `json:"emailVerified"`
	Upstream      string `json:"upstream"`
	AppliedAt     string `json:"appliedAt"`     // UTC RFC 3339
	LastAttemptAt string `json:"lastAttemptAt"` // 最近一次来登录，UTC RFC 3339
}

// PreapprovedView 预先批准的一个邮箱
type PreapprovedView struct {
	Email   string `json:"email"`
	Role    int    `json:"role"`
	AddedBy string `json:"addedBy"`
	AddedAt string `json:"addedAt"` // UTC RFC 3339
}

// Admissions 谁在等批准、谁没有通过、预先批准了哪些邮箱
type Admissions struct {
	Waiting     []ApplicantView   `json:"waiting"`
	Rejected    []ApplicantView   `json:"rejected"`
	Preapproved []PreapprovedView `json:"preapproved"`
	// MaxWaiting 最多留多少个在等的；满了新来的不建号
	MaxWaiting int `json:"maxWaiting"`
	// ExpiresInDays 放了多少天没处理就自动清掉
	ExpiresInDays   int   `json:"expiresInDays"`
	AssignableRoles []int `json:"assignableRoles"`
	DefaultRole     int   `json:"defaultRole"`
}

// PreapprovalEffect 加进预先批准的名单之后，对已经在库里的人意味着什么
type PreapprovalEffect string

const (
	// PreapprovalForNewcomer 库里没有用这个邮箱的人：他第一次来就直接进来
	PreapprovalForNewcomer PreapprovalEffect = "newcomer"
	// PreapprovalForWaiting 他正在等批准，下一次登录就进来
	PreapprovalForWaiting PreapprovalEffect = "waiting"
	// PreapprovalUnverified 正在等批准的人填的是这个邮箱，但上游没说验证过：名单对他不起作用，要直接批准
	PreapprovalUnverified PreapprovalEffect = "waiting_unverified"
	// PreapprovalLocalMember 有个用账号密码登录的成员填了这个邮箱：他用外部账号登录进来会是另一个账号
	PreapprovalLocalMember PreapprovalEffect = "local_member"
)

// PreapprovalAdded 加进名单的结果
type PreapprovalAdded struct {
	Effect PreapprovalEffect `json:"effect"`
	// Name 库里的那个人怎么称呼；没有这个人时为空
	Name string `json:"name"`
	// OutsideAllowList 配置限制了谁能来申请（MASTER_OIDC_ALLOWED_*），这个邮箱不在里面：加是加了，他来登录仍会被直接拒绝。
	// 已经在等批准的人不再问那份配置，总是 false
	OutsideAllowList bool `json:"outsideAllowList"`
}

// PreapprovalRefusal 这个邮箱为什么不加进名单
type PreapprovalRefusal string

const (
	PreapprovalListed   PreapprovalRefusal = "listed"   // 已经在名单里
	PreapprovalMember   PreapprovalRefusal = "member"   // 已经是成员，用外部账号登录：加了也没有用处
	PreapprovalRejected PreapprovalRefusal = "rejected" // 他的申请没有通过：名单不改变这个，要在「没通过」里改成批准
)

// PreapprovalRefused 没有加进名单
type PreapprovalRefused struct {
	Reason PreapprovalRefusal
	Name   string // 库里的那个人；没有时为空
}

func (e *PreapprovalRefused) Error() string {
	return fmt.Sprintf("这个邮箱没有加进预先批准的名单：%s", e.Reason)
}
