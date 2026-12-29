package model

import (
	"errors"
	"fmt"
	"time"
)

// Operator 动手管成员的人：取自这次请求凭的那条登录（库里的），⛔ 不取自请求内容
type Operator struct {
	UserID int64
	// Kind 哪一种账号（database.UserKind*），Upstream 第三方账号经哪个上游登录：决定怎么再确认一次是本人
	Kind, Upstream string
	// AuthenticatedAt 这条登录是什么时候认证的；零值 = 不知道
	AuthenticatedAt time.Time
}

// ReauthMethod 怎么再确认一次是本人
type ReauthMethod string

const (
	ReauthPassword ReauthMethod = "password" // 再交一次密码
	ReauthExternal ReauthMethod = "external" // 去外部登录那边再走一趟
)

// ReauthRequired 这条登录认证得太久了（或不知道是什么时候），做这件事要先确认是本人
type ReauthRequired struct {
	Method   ReauthMethod
	Provider string // ReauthExternal 时去哪一个上游
}

func (e *ReauthRequired) Error() string { return "要先确认是本人" }

// MemberProtection 这个成员为什么不许这样动
type MemberProtection string

const (
	ProtectedSelf   MemberProtection = "self"   // 是自己
	ProtectedAdmin  MemberProtection = "admin"  // 是管理员
	ProtectedSocial MemberProtection = "social" // 用外部账号登录，没有密码
	// ProtectedRegistered 已经注册过：密码归他自己；登不进来的「让他重新注册」
	ProtectedRegistered MemberProtection = "registered"
)

// MemberProtected 不许对这个成员这样做
type MemberProtected struct{ Reason MemberProtection }

func (e *MemberProtected) Error() string {
	return fmt.Sprintf("不许对这个成员这样做：%s", e.Reason)
}

// 加成员时的几个数：校验、列表里的可选项与说明都用这一组，页面不另写一份
const (
	// DefaultMemberRole 默认给的等级
	DefaultMemberRole = 1
	// MaxMembersPerAdd 一次最多加几个
	MaxMembersPerAdd = 50
)

// MemberRoles 加成员时可以给的等级，从低到高。不给 0 级：和没登录看到的一样
func MemberRoles() []int { return []int{1, 2, 3} }

// MemberAddResult 加一个邮箱的结果
type MemberAddResult string

const (
	MemberAddedNew      MemberAddResult = "added"   // 加上了
	MemberAlreadyListed MemberAddResult = "listed"  // 已经在名单里（不管注册了没有），没有动他
	MemberEmailInvalid  MemberAddResult = "invalid" // 不是邮箱
)

// MemberAdded 加进名单时逐个的结果，次序同请求
type MemberAdded struct {
	Email  string          `json:"email"` // 名单上的写法（小写）；不是邮箱的照填的原样
	Result MemberAddResult `json:"result"`
}

// MemberAction 能对名单上的一行做的一件事：列表里按看的人与这一行现在的样子给出，页面照着显示
type MemberAction string

const (
	MemberChangeRole  MemberAction = "change_role"
	MemberDisable     MemberAction = "disable"
	MemberEnable      MemberAction = "enable"
	MemberChangeEmail MemberAction = "change_email"
	MemberReregister  MemberAction = "reregister" // 让他重新注册：邮箱不变，登录方式清掉
	MemberEndLogins   MemberAction = "end_logins"
	MemberUnlock      MemberAction = "unlock"
	MemberDelete      MemberAction = "delete"
	MemberSetupCode   MemberAction = "setup_code" // 给他注册链接：没有配发信、他还没注册时才有
)

// SignInIssue 名单上的一个人，登录上有一件要留意的
type SignInIssue string

const (
	// EmailUnconfirmed 邮箱还没证明过是他的（database.User.EmailUnconfirmed）：只能用账号名登录，收不了验证码
	EmailUnconfirmed SignInIssue = "email_unconfirmed"
	// EmailChangedUpstream 用外部账号登录的：那边最近一次给的邮箱和名单上的不一样，现在进不来
	EmailChangedUpstream SignInIssue = "email_changed"
	// ProviderRemoved 用外部账号登录的：那一家已经不在配置里，现在进不来
	ProviderRemoved SignInIssue = "provider_removed"
)

// 凭寄到邮箱的验证码设密码、改密码、补邮箱，与给注册链接时的几种不行
var (
	ErrMailNotConfigured = errors.New("没有配发信，寄不了验证码")
	// ErrMailConfigured 配了发信就不给注册链接：他自己在登录页收验证码
	ErrMailConfigured = errors.New("配了发信，用不着注册链接")
	// ErrMailCodeInvalid 验证码不对、过期、用过了，或这个邮箱现在不能这样设密码。⛔ 分不出是哪一种
	ErrMailCodeInvalid = errors.New("验证码不对，或已经用过、已过期")
	// ErrPasswordProofChanged 本人改密码，现在该凭的是另一样（发信刚配上或刚去掉）
	ErrPasswordProofChanged = errors.New("现在改密码该凭的是另一样")
	ErrEmailAlreadySet      = errors.New("已经有邮箱了，要换得找管理员")
)

// SetupCodesKept 他手里没用掉的设定码没作废成（成了管理员、停用、重新启用时要作废）：再做一次就行
type SetupCodesKept struct{ Err error }

func (e *SetupCodesKept) Error() string {
	return fmt.Sprintf("没用掉的设定码没作废成: %v", e.Err)
}
func (e *SetupCodesKept) Unwrap() error { return e.Err }

// EndedLogins 退出登录的结果
type EndedLogins struct {
	// Sessions 退出了几条网页登录
	Sessions int
	// ProgramsKept 登录都退出了，但连着的外部程序可能没断干净：再做一次
	ProgramsKept bool
}

// SessionsKept 网页登录没退出成：以前的登录可能还能用，再做一次
type SessionsKept struct{ Err error }

func (e *SessionsKept) Error() string { return fmt.Sprintf("网页登录没退出成: %v", e.Err) }
func (e *SessionsKept) Unwrap() error { return e.Err }

// ProgramsKept 他连着的外部程序没断干净，这件事停在了半路：再做一次就行。账号停用着的时候它们用不了
type ProgramsKept struct{ Err error }

func (e *ProgramsKept) Error() string {
	return fmt.Sprintf("他连着的外部程序没断干净: %v", e.Err)
}

func (e *ProgramsKept) Unwrap() error { return e.Err }
