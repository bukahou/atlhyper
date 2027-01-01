package middleware

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"time"

	"AtlHyper/common/logger"
	"AtlHyper/common/secretdir"
	"AtlHyper/model_v3/middleware"
)

// AccountsAt 用户给的只读账号挂在哪，与 Station 自己是谁
type AccountsAt struct {
	Dir       string // 空的是清单里没有挂
	Namespace string
	PodName   string
	Reloads   bool // 采集器自己会重读，账号换了不用重启
}

// pendingFor 账号换了之后多久之内收到第一个数都算正常：采集器几秒里重起，收一次，攒一批写进库
const pendingFor = 2 * time.Minute

// accountBook 每看一遍重读一次：账号放好了、改了当场知道。采集器不会自己重读的，用的是起来时的那一份，所以另记着
type accountBook struct {
	changedAt map[string]time.Time // 起来之后才放好、改过的是什么时候
	at        AccountsAt
	started   map[string]middleware.Account
	now       map[string]middleware.Account
	mounted   bool
	unknown   int
}

func openAccounts(at AccountsAt) *accountBook {
	b := &accountBook{at: at, changedAt: map[string]time.Time{}}
	b.read(time.Time{})
	b.started = b.now
	return b
}

func (b *accountBook) read(at time.Time) {
	values, mounted, err := secretdir.Read(b.at.Dir)
	if err != nil {
		logger.Warn("中间件的账号没有读全", "err", err)
	}
	accounts, unknown := middleware.ParseAccounts(values)
	before := b.now
	b.now, b.mounted, b.unknown = map[string]middleware.Account{}, mounted, unknown
	for _, a := range accounts {
		b.now[a.Key()] = a
		if before[a.Key()] != a {
			b.changedAt[a.Key()] = at
		}
	}
	maps.DeleteFunc(b.changedAt, func(key string, _ time.Time) bool { _, still := b.now[key]; return !still })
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

// withoutNumbers 账号登录得上、却没有数：是采集器手上的不是现在这一份，还是刚换、第一次还没有收到
func (b *accountBook) withoutNumbers(a *middleware.Account, now time.Time) string {
	switch {
	case !b.at.Reloads && b.started[a.Key()] != *a:
		return middleware.StateNeedsRestart
	case b.at.Reloads && now.Sub(b.changedAt[a.Key()]) < pendingFor:
		return middleware.StateAccountPending
	}
	return middleware.StateNoData
}

// stamp 挂着账号的目录上一次换内容是什么时候：K8s 换的时候整个换一遍
func (b *accountBook) stamp() time.Time {
	info, err := os.Stat(b.at.Dir)
	if err != nil { // 没有挂的一直是这样
		return time.Time{}
	}
	return info.ModTime()
}

var ordinal = regexp.MustCompile(`-[0-9]+$`)

func (b *accountBook) place(all []*found) *middleware.AccountPlace {
	if !b.mounted {
		return nil
	}
	out := &middleware.AccountPlace{
		Namespace: b.at.Namespace, Secret: middleware.AccountsSecret, Workload: ordinal.ReplaceAllString(b.at.PodName, ""), Unrecognized: b.unknown, Reloads: b.at.Reloads,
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
