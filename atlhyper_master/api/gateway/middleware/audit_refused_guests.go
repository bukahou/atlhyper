package middleware

import (
	"context"
	"net/http"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 没登录的人调要登录的写接口，一律被拒。每次都写一条审计的话，有人不停地试，库会一直长、正常的写也跟着变慢；
// 一条不写又看不出有人在试。所以每分钟只逐条记前几次，超出的只计数，隔一段时间合成一条。
// 登录着的人不管成没成，照旧每次都记
const (
	// guestRefusalsPerSource 一个来源（IPv6 一段 /64 算一个）每分钟逐条记几次：点错了、登录刚过期的够用
	guestRefusalsPerSource = 10
	// guestRefusalsPerMinute 所有来源合计每分钟逐条记几次：很多个来源一起来时靠它
	guestRefusalsPerMinute = 60
	// foldGuestRefusalsEvery 超出的隔多久合成一条
	foldGuestRefusalsEvery = 10 * time.Minute
)

// guestRefusals 数没登录的人被拒了几次。来源的表每分钟清空，而且合计满了就不再往里加，最多 guestRefusalsPerMinute 个
type guestRefusals struct {
	mu       sync.Mutex
	minute   time.Time
	total    int
	bySource map[string]int

	folded int       // 还没写进审计的次数
	since  time.Time // 从什么时候攒起
	timer  *time.Timer
}

// admit 这一次要不要逐条记。不记的计进合起来的那一条，由 fold 在 foldGuestRefusalsEvery 之后写
func (g *guestRefusals) admit(source string, now time.Time, fold func()) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if minute := now.Truncate(time.Minute); !minute.Equal(g.minute) || g.bySource == nil {
		g.minute, g.total, g.bySource = minute, 0, map[string]int{}
	}
	if g.total < guestRefusalsPerMinute && g.bySource[source] < guestRefusalsPerSource {
		g.total++
		g.bySource[source]++
		return true
	}
	if g.folded == 0 {
		g.since = now
		g.timer = time.AfterFunc(foldGuestRefusalsEvery, fold)
	}
	g.folded++
	return false
}

// take 取走攒着的次数；没有时 n 为 0
func (g *guestRefusals) take() (n int, since time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.timer != nil {
		g.timer.Stop()
		g.timer = nil
	}
	n, since, g.folded = g.folded, g.since, 0
	return n, since
}

// writeFoldedRefusals 把攒着的合成一条写进审计：没有是谁、没有来源，时刻是开始攒的那一刻、用时是攒了多久
func (a *AuditRecorder) writeFoldedRefusals() {
	n, since := a.guests.take()
	if n == 0 {
		return
	}
	entry := &database.AuditLog{Timestamp: since, DurationMs: time.Since(since).Milliseconds(), FoldedCount: n, Source: "web",
		Action: database.AuditActionRefuse, Resource: database.AuditResourceGuestWrite, StatusCode: http.StatusUnauthorized, ErrorMessage: CodeLoginRequired}
	ctx, cancel := context.WithTimeout(context.Background(), auditWriteTimeout)
	defer cancel()
	if err := a.repo.Create(ctx, entry); err != nil {
		auditLog.Warn("没登录被拒的写操作合起来的那一条没写成", "count", n, "err", err)
	}
}
