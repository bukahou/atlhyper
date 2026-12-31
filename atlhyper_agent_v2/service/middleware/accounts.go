package middleware

import (
	"regexp"
	"slices"

	"AtlHyper/common/logger"
	"AtlHyper/common/secretdir"
	"AtlHyper/model_v3/middleware"
)

// AccountsAt 用户给的只读账号挂在哪，与 Station 自己是谁
type AccountsAt struct {
	Dir       string // 空的是清单里没有挂
	Namespace string
	PodName   string
}

// accountBook 每看一遍重读一次：账号放好了、改了当场知道。采集器用的是起来时的那一份，所以另记着
type accountBook struct {
	at      AccountsAt
	started map[string]middleware.Account
	now     map[string]middleware.Account
	mounted bool
	unknown int
}

func openAccounts(at AccountsAt) *accountBook {
	b := &accountBook{at: at}
	b.read()
	b.started = b.now
	return b
}

func (b *accountBook) read() {
	values, mounted, err := secretdir.Read(b.at.Dir)
	if err != nil {
		logger.Warn("中间件的账号没有读全", "err", err)
	}
	accounts, unknown := middleware.ParseAccounts(values)
	b.now, b.mounted, b.unknown = map[string]middleware.Account{}, mounted, unknown
	for _, a := range accounts {
		b.now[a.Key()] = a
	}
}

// keyOf 这个实例的账号该写成什么键；不收账号的几种是空的
func keyOf(one *found) string {
	switch one.kind {
	case middleware.KindPostgreSQL, middleware.KindMySQL, middleware.KindRedis:
		return middleware.AccountKey(one.kind, one.pod.Namespace, one.group)
	}
	return ""
}

func (b *accountBook) of(one *found) *middleware.Account {
	if a, ok := b.now[keyOf(one)]; ok {
		return &a
	}
	return nil
}

// changed 采集器手上的不是现在这一份
func (b *accountBook) changed(a *middleware.Account) bool { return b.started[a.Key()] != *a }

var ordinal = regexp.MustCompile(`-[0-9]+$`)

func (b *accountBook) place(all []*found) *middleware.AccountPlace {
	if !b.mounted {
		return nil
	}
	out := &middleware.AccountPlace{
		Namespace: b.at.Namespace, Secret: middleware.AccountsSecret, Workload: ordinal.ReplaceAllString(b.at.PodName, ""), Unrecognized: b.unknown,
	}
	for key := range b.now {
		if !slices.ContainsFunc(all, func(one *found) bool { return keyOf(one) == key }) {
			out.Unmatched = append(out.Unmatched, key)
		}
	}
	slices.Sort(out.Unmatched)
	return out
}

// statesAboutAccount 这几种都要用户去动那个 Secret，或动数据库里的那个账号
var statesAboutAccount = []string{
	middleware.StateNeedsAccount, middleware.StateNeedsPassword, middleware.StateAccountRejected, middleware.StateAccountInvalid, middleware.StateNeedsRestart, middleware.StateRefused,
}
