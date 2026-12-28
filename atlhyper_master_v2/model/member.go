package model

import (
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
	// ProtectedApplicant 还不是成员：在等批准，或没有通过。只能批准、拒绝、删除他的申请
	ProtectedApplicant MemberProtection = "applicant"
)

// MemberProtected 不许对这个成员这样做
type MemberProtected struct{ Reason MemberProtection }

func (e *MemberProtected) Error() string {
	return fmt.Sprintf("不许对这个成员这样做：%s", e.Reason)
}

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
