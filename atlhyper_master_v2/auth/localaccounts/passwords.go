package localaccounts

import (
	"context"
	"errors"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/membership"
)

// watchedPasswords 口令的存储（内核自己的表），另记下一次登录里最后交出去的是哪一份。
//
// 内核交出「口令对」之前会再读一次口令、与核对过的那一份比，之后就不看了；而会话是我们自己写的，写进去之前口令还可能换掉。
// 所以写完会话再比一次，比的就是这里记下的那一份
type watchedPasswords struct {
	localaccount.PasswordStore
	roster Roster
	db     database.Queryer
}

// registering 这次设的是第一个口令：凭着来的是哪个邮箱，与最后算不算数
type registering struct {
	email string // 名单上的写法；没有邮箱的账号为空
	// lost 口令没设上：别处先设了，或核对完码之后名单里的那一行变了
	lost bool
}

type registeringKey struct{}

// watchRegistration 在返回的 ctx 上设第一个口令，写进去的那一刻核对名单上的邮箱还是不是 email
func watchRegistration(ctx context.Context, email string) (context.Context, *registering) {
	r := &registering{email: email}
	return context.WithValue(ctx, registeringKey{}, r), r
}

// SavePassword 存下第一个口令 = 注册：同时占住名单里的那一行。存口令那条写带着「现在没有口令」的条件，几处一起设只成一个；
// 外部账号占一行时带着「没有口令」的条件。存成之后才发现那一行已经变了（外部账号抢在前面占走、管理员恰好换了邮箱、停用了）的，
// 这个口令不算，当成码作废了
func (p watchedPasswords) SavePassword(ctx context.Context, id account.UserID, oldHash string, rec localaccount.PasswordRecord) (bool, error) {
	saved, err := p.PasswordStore.SavePassword(ctx, id, oldHash, rec)
	if err != nil || oldHash != "" {
		return saved, err
	}
	first, watched := ctx.Value(registeringKey{}).(*registering)
	if !watched { // 启动时建第一个管理员：没有邮箱
		first = &registering{}
	}
	if !saved {
		first.lost = true
		return false, nil
	}
	err = p.roster.RegisterLocal(ctx, p.db, accountID(id), first.email)
	var refused *membership.Refused
	switch {
	case errors.As(err, &refused):
		first.lost = true
		return false, p.PasswordStore.RemovePassword(ctx, id)
	case err != nil: // 口令存下了，名单上还写着没注册；有口令的一行别人占不走，下次登录时补记
		log.ErrorContext(ctx, "口令设好了，没记下注册的时间", "user_id", accountID(id), "err", err)
	}
	return true, nil
}

// checkedPassword 一次登录比对的那一份口令。比哈希，不比改口令的时刻：时刻只到秒
type checkedPassword struct {
	userID account.UserID
	hash   string
}

type checkedPasswordKey struct{}

// watchPassword 在返回的 ctx 上做的登录，比对的那一份记在 checked 里。一次登录用一个
func watchPassword(ctx context.Context) (context.Context, *checkedPassword) {
	checked := &checkedPassword{}
	return context.WithValue(ctx, checkedPasswordKey{}, checked), checked
}

func (p watchedPasswords) LoadPassword(ctx context.Context, id account.UserID) (localaccount.PasswordRecord, error) {
	rec, err := p.PasswordStore.LoadPassword(ctx, id)
	if checked, ok := ctx.Value(checkedPasswordKey{}).(*checkedPassword); ok && err == nil {
		*checked = checkedPassword{userID: id, hash: rec.Hash}
	}
	return rec, err
}

// stillCurrent 现在存着的还是不是 checked 记下的那一份。没有口令（被收回了）算不是
func (p watchedPasswords) stillCurrent(ctx context.Context, checked checkedPassword) (bool, error) {
	rec, err := p.PasswordStore.LoadPassword(ctx, checked.userID)
	return checked.hash != "" && rec.Hash == checked.hash, err
}
