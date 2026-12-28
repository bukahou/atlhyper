package localaccounts

import (
	"context"
	"errors"
	"fmt"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master_v2/auth/accountname"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/logger"
)

// FirstAdmin 配置里的第一个管理员
type FirstAdmin struct {
	Username    string
	Password    string
	DisplayName string
}

// Admins 谁是进得来的管理员（database.UserRepository 满足）
type Admins interface {
	UsableAdmins(ctx context.Context) ([]int64, error)
}

// EnsureFirstAdmin 还没有进得来的管理员时，按配置建出第一个。已经有管理员的不再建：最初的那个删掉之后，不会在下一次启动时带着配置里的
// 初始口令回来。已经有这个名字的什么都不做 ——
// 以前按别的规则起的名字、已经改过或收回过的口令都不碰，配置里的初始口令之后填什么都不影响启动。
// 要新建而名字或初始口令不合规则时返回错误（主控启动失败），写明是哪一条。建好之后不要求第一次登录改口令
func (a *LocalAccounts) EnsureFirstAdmin(ctx context.Context, admin FirstAdmin, admins Admins) error {
	if admin.Username == "" || admin.Password == "" {
		log.Info("未配置默认管理员，跳过创建")
		return nil
	}
	// 自己先查：内核先看名字合不合现在的规则、再看有没有这个人，以前起的名字会让每次启动都失败
	taken, err := a.cfg.Users.UsernameTaken(ctx, admin.Username)
	if err != nil {
		return fmt.Errorf("查默认管理员在不在: %w", err)
	}
	if taken {
		log.Info("管理员用户已存在，跳过创建", logger.KeyUsername, admin.Username)
		return nil
	}
	existing, err := admins.UsableAdmins(ctx)
	if err != nil {
		return fmt.Errorf("查有没有管理员: %w", err)
	}
	if len(existing) > 0 {
		log.Info("已经有管理员，不再按配置建第一个", "admins", len(existing))
		return nil
	}
	if problem := accountname.Problem(admin.Username); problem != "" {
		return fmt.Errorf("MASTER_ADMIN_USERNAME 不合账号规则（%s）：%d–%d 个字符，只许小写字母、数字和 . _ -，以字母或数字开头",
			problem, accountname.MinLen, accountname.MaxLen)
	}
	created, err := a.kernel.Admin.Bootstrap(ctx, localaccount.BootstrapAccount{Username: admin.Username, Password: admin.Password,
		Name: admin.DisplayName, SkipMustChange: true, AppData: accountData{role: database.UserRoleAdmin}})
	if err != nil {
		return explainFirstAdmin(err)
	}
	log.Info("已创建默认管理员", "user_id", accountID(created.UserID), logger.KeyUsername, admin.Username)
	return nil
}

// explainFirstAdmin 初始口令不合要求时写清是哪一条（⛔ 不写口令）
func explainFirstAdmin(err error) error {
	var kernel *localaccount.Error
	if !errors.As(err, &kernel) || kernel.Code != localaccount.CodePasswordRejected || len(kernel.Problems) == 0 {
		return fmt.Errorf("创建默认管理员: %w", err)
	}
	p := kernel.Problems[0]
	why := map[string]string{
		localaccount.ProblemTooShort:          fmt.Sprintf("太短，至少 %d 个字符", p.Params["min"]),
		localaccount.ProblemTooLong:           fmt.Sprintf("太长，最多 %d 个字符", p.Params["max"]),
		localaccount.ProblemCommon:            "太常见，换一个别人猜不到的",
		localaccount.ProblemSameAsIdentifier:  "不能和账号一样",
		localaccount.ProblemInvalidCharacters: "里有不能用的字符（如控制字符）",
	}[p.Problem]
	if why == "" {
		why = p.Problem
	}
	return fmt.Errorf("MASTER_ADMIN_PASSWORD 不合密码规则：%s（还没有这个管理员，要用它建出来；改好之后再启动）", why)
}
