package localaccounts

import (
	"context"
	"strings"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master_v2/database"
)

// States 成员页要的：这几个本地账号设没设过口令、锁到什么时候。内核没有列出的方法，直接读它的两张表，锁没锁按它的规则判。
//
// 计数里的登录名是别人填的原文，可能是误填的口令：只按已有账号的名字去取，对不上的一概不读出来
func (a *LocalAccounts) States(ctx context.Context, users []*database.User) (map[int64]AccountState, error) {
	keysOf := map[int64][]string{}
	var keys []string
	for _, u := range users {
		if u.Kind == database.UserKindLocal {
			keysOf[u.ID] = counterKeys(u)
			keys = append(keys, keysOf[u.ID]...)
		}
	}
	out := map[int64]AccountState{}
	if len(keys) == 0 {
		return out, nil
	}
	holders, err := a.cfg.Users.PasswordHolders(ctx)
	if err != nil {
		return nil, err
	}
	counters, err := a.cfg.Users.SignInCounters(ctx, keys)
	if err != nil {
		return nil, err
	}
	for id, own := range keysOf {
		out[id] = AccountState{HasPassword: holders[id], LockedUntil: a.lockedUntil(own, counters)}
	}
	return out, nil
}

// counterKeys 内核给一个账号记失败次数的几个键：每个登录名（账号名、邮箱）的原文与规范写法（我们的本来就是小写，以前的账号名可能带大写）、
// 折叠大小写的；另有按编号的
func counterKeys(u *database.User) []string {
	keys := []string{"\x00user:" + string(kernelID(u.ID))}
	for _, name := range []string{u.Username, u.Email} {
		if name == "" {
			continue
		}
		lower := strings.ToLower(name)
		keys = append(keys, lower, "\x00fold:"+lower)
		if name != lower {
			keys = append(keys, name)
		}
	}
	return keys
}

// lockedUntil 几个键里最晚的那个；都没锁为零值
func (a *LocalAccounts) lockedUntil(keys []string, counters map[string]database.SignInCounter) time.Time {
	var latest time.Time
	rules, now := a.kernel.ThrottleRules(), a.now()
	for _, k := range keys {
		c, ok := counters[k]
		if !ok {
			continue
		}
		state := localaccount.CounterState{Count: c.Fails, FirstFailAt: c.FirstFail, DecayFrom: c.DecayFrom}
		if until := rules.Hold(localaccount.CounterLoginAccount, state, now).LockedUntil; until.After(latest) {
			latest = until
		}
	}
	return latest
}
