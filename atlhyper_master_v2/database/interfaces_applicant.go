// interfaces_applicant.go 还没进得来的人（第一次用外部账号登录、要管理员批准）与预先批准的邮箱。

package database

import (
	"context"
	"strings"
	"time"
)

// MaxWaitingApplicants 最多留多少个在等批准的：谁都能来申请，没有上限的话库会被灌大
const MaxWaitingApplicants = 100

// Applicant 还不是成员的人：在等批准（UserStatusWaiting），或没有通过（UserStatusRejected）。
// 什么时候申请的是 CreatedAt
type Applicant struct {
	User
	// EmailVerified 上游说这个邮箱验证过没有
	EmailVerified bool
	// LastAttemptAt 最近一次来登录
	LastAttemptAt time.Time
}

// PreapprovedEmail 预先批准的一个邮箱
type PreapprovedEmail struct {
	Email     string // 见 NormalizeEmail
	Role      int    // 进来就是这一级，1–3
	AddedByID int64
	AddedBy   string // 加的时候怎么称呼，见 User.Label
	CreatedAt time.Time
}

// NormalizeEmail 按邮箱认人时比的写法：不分大小写
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// ApplicantRepository 还没进得来的人。每条写都带着「现在是哪种状态」的条件：两个人同时点，只成一个
type ApplicantRepository interface {
	// List 在等的与没通过的，按申请的先后
	List(ctx context.Context) ([]*Applicant, error)
	// Approve 从 from（在等，或没通过）变成启用、role 级。这期间已经不是 from 了 → ErrApplicantChanged
	Approve(ctx context.Context, id int64, from, role int) error
	// Reject 从在等变成没通过；DeleteRejected 删掉没通过的，连同外部身份。已经不是那个状态了 → ErrApplicantChanged
	Reject(ctx context.Context, id int64) error
	DeleteRejected(ctx context.Context, id int64) error
	// DeleteWaitingBefore 删掉在 before 之前申请、还在等的，连同外部身份，返回删掉的
	DeleteWaitingBefore(ctx context.Context, before time.Time) ([]*Applicant, error)
	// RecordAttempt 记下他又来登录了一次
	RecordAttempt(ctx context.Context, id int64) error
	// UsePreapproval 还在等的人，邮箱在预先批准的名单里就放他进来：变成启用、名单上的等级，名单里的那一条随之用掉并返回。
	// 不在名单里、或他已经不在等了 → (nil, nil)，什么都不动。email 要上游这一次说验证过
	UsePreapproval(ctx context.Context, id int64, email string) (*PreapprovedEmail, error)
}

// PreapprovedEmailRepository 预先批准的名单
type PreapprovedEmailRepository interface {
	// List 按加的先后
	List(ctx context.Context) ([]*PreapprovedEmail, error)
	// Add 已经在名单里 → ErrEmailPreapproved
	Add(ctx context.Context, email *PreapprovedEmail) error
	// Remove 返回去掉的那一条；没有 → ErrEmailNotPreapproved
	Remove(ctx context.Context, email string) (*PreapprovedEmail, error)
}

// ApplicantDialect 还没进得来的人与预先批准的名单的 SQL 方言
type ApplicantDialect interface {
	SelectApplicants() (query string, args []any)
	SelectWaitingBefore(before time.Time) (query string, args []any)
	ScanApplicant(row interface{ Scan(...any) error }) (*Applicant, error)
	// Admit 从 from 变成启用、role 级；SetRejected 从在等变成没通过。不是那个状态的一行都不改
	Admit(id int64, from, role int, now time.Time) (query string, args []any)
	SetRejected(id int64, now time.Time) (query string, args []any)
	RecordAttempt(id int64, now time.Time) (query string, args []any)
	// DeleteIdentities、DeleteApplicant 只删状态是 status 的
	DeleteIdentities(id int64, status int) (query string, args []any)
	DeleteApplicant(id int64, status int) (query string, args []any)

	SelectPreapproved() (query string, args []any)
	InsertPreapproved(email *PreapprovedEmail, now time.Time) (query string, args []any)
	// TakePreapproved 去掉一条并返回它
	TakePreapproved(email string) (query string, args []any)
	ScanPreapproved(row interface{ Scan(...any) error }) (*PreapprovedEmail, error)
	// IsDuplicateEmail 写入失败是否因为这个邮箱已经在名单里
	IsDuplicateEmail(err error) bool
}
