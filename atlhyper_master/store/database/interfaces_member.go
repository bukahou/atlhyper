// interfaces_member.go 成员名单：谁能进来只看这一份。

package database

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// NormalizeEmail 按邮箱认人时比的写法：不分大小写。名单上存的就是它，拿来比、拿来查的也都先换成它。
//
// 只有 A–Z 变小写，与 SQL 的 lower() 一样（迁移 00114 用它写名单）。⛔ 不用 strings.ToLower：它把开尔文 U+212A、带点的 İ 这类字符
// 也变成英文字母，两个不同的邮箱就会当成同一个
func NormalizeEmail(email string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, strings.TrimSpace(email))
}

// Queryer 一条连接或一个事务（*sql.DB、*sql.Tx）
type Queryer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// NewMember 加进名单的一个人：还没注册，凭这个邮箱来登记
type NewMember struct {
	Email     string
	Role      int
	AddedByID int64
	AddedBy   string // 加的时候怎么称呼，见 User.FriendlyLabel
}

// MemberRepository 成员名单：users 里的一行人就是名单上的一行，邮箱（NormalizeEmail）是钥匙。
//
// 每个方法都在调用方给的连接或事务（on）上做：要和别的写一起成、一起退的，开一个事务（InTx）都交进来；写了几条语句的几个只能在事务里调。
// 占住一行、并进来、清掉，第一条都是带条件的写：先拿到写锁，两个人抢同一行只成一个，⛔ 不先查再写。
//
// 能不能放进来的判断集中在 auth/membership，⛔ 别处不直接用它来放人
type MemberRepository interface {
	// InTx 开一个事务做 do 里的几件，do 返回错误就整个退回。与别的写撞上被退回时 do 会从头再做一次：⛔ 不在里面改外面的东西，要带出去的每次重新赋值
	InTx(ctx context.Context, do func(on Queryer) error) error
	// FindByEmail 名单里这个邮箱的那一行；没有返回 (nil, nil)
	FindByEmail(ctx context.Context, on Queryer, email string) (*User, error)
	// Add 加一个还没注册的人，返回编号；已经在名单里返回 0、什么都不做
	Add(ctx context.Context, on Queryer, m NewMember) (int64, error)
	// ClaimExternal 占住 email 那一行（还没注册、启用着、没有口令）：改成第三方账号、绑上外部身份，回填两边的编号；要在事务里。
	// 没有这样的一行返回 false。稳定键已被占 → ErrInternalIDTaken；身份已属于别人 → ErrIdentityExists（都要把事务退回）
	ClaimExternal(ctx context.Context, on Queryer, email string, user *SocialUser, identity *SocialIdentity) (bool, error)
	// ClaimLocal 本地账号刚设了第一个口令：没记过注册时间的记上。他已经不是启用着的本地账号（同时有人用外部账号占住了这一行）、
	// 名单上的邮箱已经不是 email（空 = 没有邮箱）时返回 false
	ClaimLocal(ctx context.Context, on Queryer, id int64, email string) (bool, error)
	// Absorb 把 email 那一行（还没注册、启用着、没有口令）并进 id 这个第三方账号：那一行删掉，邮箱、等级、谁加的搬过来；要在事务里。
	// 返回并进来的那一行；没有这样的一行返回 (nil, nil)。只剩他一个进得来的管理员时，等级不往下改
	Absorb(ctx context.Context, on Queryer, id int64, email string) (*User, error)
	// ResetSignIn 换成 email（可以和原来的一样），回到还没注册：外部身份、口令、没用掉的码删掉，网页登录全部作废；编号、名字、等级、启停不动。
	// 要在事务里。没有这个人 → ErrUserNotFound；是管理员 → ErrMemberIsAdmin；名单里已经有别人用它 → ErrEmailTaken
	ResetSignIn(ctx context.Context, on Queryer, id int64, email string) error
	// SwitchToLocal 第三方账号改成本地账号：外部身份删掉，网页登录全部作废；编号、名字、邮箱、等级、启停、注册时间不动，还没有口令；没有邮箱也没有账号名的，起一个「user-编号」当账号名。
	// 要在事务里。没有这个第三方账号 → ErrUserNotFound
	SwitchToLocal(ctx context.Context, on Queryer, id int64) error
}

// MemberDialect 成员名单的 SQL 方言。收 on 的几个要把写到的那一行取回来：有的数据库一句就行（RETURNING），有的要分几句，所以在 on 上自己做完、给回结果
type MemberDialect interface {
	SelectByEmail(email string) (query string, args []any)
	// SelectByID 人的账号；服务账号不算
	SelectByID(id int64) (query string, args []any)
	ScanMember(row interface{ Scan(...any) error }) (*User, error)
	// Insert 返回新的编号；已经在名单里时一行都不写、返回 0
	Insert(ctx context.Context, on Queryer, m NewMember, now time.Time) (int64, error)
	// ClaimExternal 返回占住的那一行的编号；没有还没注册的这一行返回 0
	ClaimExternal(ctx context.Context, on Queryer, email string, u *SocialUser, now time.Time) (int64, error)
	ClaimLocal(id int64, email string, now time.Time) (query string, args []any)
	// TakeUnregistered 删掉还没注册的一行并返回它，没有返回 (nil, nil)；on 要是事务。AdoptRow 把 from 的邮箱、等级、谁加的写到 id 这个第三方账号上
	TakeUnregistered(ctx context.Context, on Queryer, email string) (*User, error)
	AdoptRow(id int64, from *User, open OpenUpstreams, now time.Time) (query string, args []any)
	// ResetSignIn 不是人、是管理员时一行都不改
	ResetSignIn(id int64, email string, now time.Time) (query string, args []any)
	SwitchToLocal(id int64, now time.Time) (query string, args []any)
	// DeleteIdentities、DeletePassword、DeleteCodes 删这个人的外部身份、口令、没用掉的码（后两样在身份内核的表里）
	DeleteIdentities(id int64) (query string, args []any)
	DeletePassword(id int64) (query string, args []any)
	DeleteCodes(id int64) (query string, args []any)
	// IsDuplicate 写入失败是否因为撞了唯一约束
	IsDuplicate(err error) bool
}
