package localaccounts

import (
	"context"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/localaccount"
)

// watchedPasswords 口令的存储（内核自己的表），另记下一次登录里最后交出去的是哪一份。
//
// 内核交出「口令对」之前会再读一次口令、与核对过的那一份比，之后就不看了；而会话是我们自己写的，写进去之前口令还可能换掉。
// 所以写完会话再比一次，比的就是这里记下的那一份
type watchedPasswords struct {
	localaccount.PasswordStore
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
