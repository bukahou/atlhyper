// Package membership 谁能进来，只看这一处：成员名单。
//
// 一行一个邮箱，一行就是一个人（users 里的一行）。管理员加的一行还没注册；本人设了第一个口令，或第一次用外部账号登录，就占住那一行、
// 算注册过。不在名单里，哪种方式都进不来；一个邮箱只用一种方式登录。
//
// 外部登录与设口令都来问它，⛔ 两个入口不各写一套。放进来之后每次请求只看 users.status，不再问这里：不在名单 = 那一行已经删了。
//
// 邮箱是不是本人的不归这里判：调用方先确认（外部登录看上游说没说验证过，设口令看验证码），再拿来问
package membership

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

// Reason 名单为什么不放他进来
type Reason string

const (
	NotListed Reason = "not_listed" // 不在名单里
	Disabled  Reason = "disabled"   // 在名单里，停用着
	// RegisteredWithPassword、RegisteredWithExternal 这个邮箱已经注册过，当时用的是口令、是某个外部账号（可能就是这一家的另一个账号）
	RegisteredWithPassword Reason = "registered_with_password"
	RegisteredWithExternal Reason = "registered_with_external"
)

// Refused 名单不放他进来
type Refused struct {
	Reason Reason
	// Upstream 当时用的是哪个上游（RegisteredWithExternal 时）
	Upstream string
}

func (e *Refused) Error() string { return fmt.Sprintf("名单不放他进来：%s", e.Reason) }

// Method 用哪种方式登录
type Method string

const (
	Password Method = "password"
	External Method = "external"
)

// Standing 一个邮箱在名单里是什么情形；零值 = 不在名单里
type Standing struct {
	UserID int64 // 0 = 不在名单里
	// Registered 注册过；Method、Upstream 当时用的方式与上游
	Registered bool
	Method     Method
	Upstream   string
	Disabled   bool
	// Unconfirmed 注册过，而这个邮箱还没证明过是他的（database.User.EmailUnconfirmed）：收不了验证码
	Unconfirmed bool
}

// Rejoined 上游给的邮箱换了，而名单里有新的那一行：并回到原来的账号上
type Rejoined struct {
	Role    int    // 现在的等级：新的那一行上写的；只剩他一个管理员时不往下改
	AddedBy string // 新的那一行是谁加的
	Was     string // 名单上原来的邮箱
}

// Roster 成员名单（对外 Facade）。改名单的几个都在调用方给的连接或事务（on）上做，要和自己的写一起成、一起退就用 InTx
type Roster interface {
	InTx(ctx context.Context, do func(on database.Queryer) error) error
	// Find 这个邮箱在名单里是什么情形
	Find(ctx context.Context, on database.Queryer, email string) (Standing, error)
	// Add 加几个还没注册的人，返回各自加上了没有（false = 已经在名单里）；要在事务里
	Add(ctx context.Context, on database.Queryer, members []database.NewMember) ([]bool, error)
	// RegisterExternal 第一次用外部账号登录：占住 email 那一行、绑上身份，回填两边的编号；要在事务里。不行 → *Refused
	RegisterExternal(ctx context.Context, on database.Queryer, email string, user *database.SocialUser, identity *database.SocialIdentity) error
	// RegisterLocal 刚给这个人存下第一个口令：记成注册过。email 是他凭着来的那个邮箱（没有邮箱的账号为空）。
	// 这期间那一行被外部账号占走了、换了邮箱、停用了、删了 → *Refused，调用方要把刚存的口令去掉
	RegisterLocal(ctx context.Context, on database.Queryer, userID int64, email string) error
	// Rejoin 一个第三方账号的上游邮箱换成了 email：名单里有还没注册的这一行就并过来。没有返回 (nil, nil)；要在事务里
	Rejoin(ctx context.Context, on database.Queryer, userID int64, email string) (*Rejoined, error)
	// ResetSignIn 换成 email（可以和原来一样）、回到还没注册：外部身份、口令、没用掉的码、网页登录一起没；要在事务里。
	// 错误见 database.MemberRepository。连着的外部程序不在这里断
	ResetSignIn(ctx context.Context, on database.Queryer, userID int64, email string) error
	// SwitchToPassword 用外部账号登录的改成用口令登录（还没有口令，要另给他一条设口令的路）：那个外部身份从此不认；要在事务里
	SwitchToPassword(ctx context.Context, on database.Queryer, userID int64) error
}
