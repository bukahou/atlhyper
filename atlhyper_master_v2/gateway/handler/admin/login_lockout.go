package admin

import (
	"strings"
	"sync"
	"time"
)

// 连续输错密码的锁定参数（同时随登录失败的响应下发，页面照着说）
const (
	loginMaxFails          = 5
	loginLockFor           = 15 * time.Minute
	loginLockoutMaxEntries = 10000
)

// loginLockout 按账号名计连续失败，到 loginMaxFails 次锁 loginLockFor。
//
// 不存在的账号同样计数、同样锁，回答与真账号一致：从响应看不出账号在不在。
// 只在内存（Master 单副本）：重启后计数清零，攻击方无法让 Master 重启，可以接受。
// 条目有上限：满了先清过期的，仍满则挤掉最早失败、且没锁着的那条；都锁着时挤掉最早解锁的那条
type loginLockout struct {
	mu      sync.Mutex
	entries map[string]*lockEntry
}

type lockEntry struct {
	fails       int
	lastFail    time.Time
	lockedUntil time.Time
}

func newLoginLockout() *loginLockout {
	return &loginLockout{entries: map[string]*lockEntry{}}
}

func lockoutKey(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// lockedFor 还要锁多久；没锁为 0
func (l *loginLockout) lockedFor(username string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[lockoutKey(username)]
	if e == nil || !e.lockedUntil.After(now) {
		return 0
	}
	return e.lockedUntil.Sub(now)
}

// recordFailure 记一次失败；连续第 loginMaxFails 次时锁上。上一次失败已过 loginLockFor 的从头计
func (l *loginLockout) recordFailure(username string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := lockoutKey(username)
	e := l.entries[key]
	if e == nil {
		l.makeRoom(now)
		e = &lockEntry{}
		l.entries[key] = e
	}
	if now.Sub(e.lastFail) > loginLockFor {
		e.fails = 0
	}
	e.fails++
	e.lastFail = now
	if e.fails >= loginMaxFails {
		e.lockedUntil = now.Add(loginLockFor)
		e.fails = 0
	}
}

// reset 登录成功：清零
func (l *loginLockout) reset(username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, lockoutKey(username))
}

// makeRoom 条目满了：先清过期的（没锁着且上次失败已过 loginLockFor），仍满则挤掉最早失败、没锁着的那条；
// 全都锁着时挤掉最早解锁的那条（上限任何时候都成立；要挤掉某个刚锁上的账号，得先锁上比它多的新条目）
func (l *loginLockout) makeRoom(now time.Time) {
	if len(l.entries) < loginLockoutMaxEntries {
		return
	}
	for k, e := range l.entries {
		if !e.lockedUntil.After(now) && now.Sub(e.lastFail) > loginLockFor {
			delete(l.entries, k)
		}
	}
	if len(l.entries) < loginLockoutMaxEntries {
		return
	}
	oldest, soonest := "", ""
	for k, e := range l.entries {
		if e.lockedUntil.After(now) {
			if soonest == "" || e.lockedUntil.Before(l.entries[soonest].lockedUntil) {
				soonest = k
			}
			continue
		}
		if oldest == "" || e.lastFail.Before(l.entries[oldest].lastFail) {
			oldest = k
		}
	}
	if oldest == "" {
		oldest = soonest
	}
	delete(l.entries, oldest)
}
