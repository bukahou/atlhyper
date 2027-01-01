package probes

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/probe"
)

// outcome 一次探测算什么
type outcome int

const (
	outcomeOpened outcome = iota
	outcomeFailed
	// outcomeInside 从集群里面连不上，说不出外面打不打得开（model.ProbeStateInsideBlocked）
	outcomeInside
	// outcomeUnverified 有回应（4xx），但不知道好不好：没人填过检查地址，默认打开的首页也从来没打开成功过
	outcomeUnverified
)

// fromStart 一直都算：4xx 从最早的数据起就按没打开算
var fromStart = time.Unix(0, 0).UTC()

// rule 一个域名的探测结果怎么算。
//
// 没收到回应、5xx、期望之外的 3xx 一律算没打开。4xx 分两种：接口类服务的首页本来就回 404，健康检查在别的地址，
// 没人填过检查地址时只说明「有回应」；而以前打得开、现在变成 4xx 的（路由丢了多半是 404），和有人填过检查地址的，算没打开。
//
// 404 是网关自己回的还是应用回的，这里不分：两者的回应头可以完全一样（都是没有 Server 头的 text/plain），认不准；
// 只按路径前缀转发的入口，首页由网关回 404 也是正常的
type rule struct {
	target     probe.Target
	configured bool
	// verifiedFrom 从这一刻起 4xx 算没打开：填检查地址的时刻与第一次打开成功的时刻，取早的；零值 = 两样都没有
	verifiedFrom time.Time
	// unread 以前打没打开成功过这一次没读到：这时的 4xx 先不下结论
	unread bool
	// insideFrom 从这一刻起，从集群里面连不上不算没打开：从来没有过回应的一直是，有人确认过从外面打得开的从确认起；零值 = 照算
	insideFrom time.Time
	// reachUnread 从里面以前有没有过回应没查到：这时的连不上先不下结论
	reachUnread bool
	outside     *database.ProbeOutside // 谁、什么时候确认过从外面打得开；没有为 nil
}

// connectFailed 没连上，或等不到回应。域名解析、证书的问题从外面看也一样，不在里面
func connectFailed(errorType string) bool {
	return errorType == probe.ErrorConnect || errorType == probe.ErrorTimeout
}

// inside 这一刻从集群里面连不上，算不算说不出外面怎样
func (r rule) inside(at time.Time) bool {
	return r.reachUnread || !r.insideFrom.IsZero() && !at.Before(r.insideFrom)
}

// verified 这一刻的 4xx 算不算没打开
func (r rule) verified(at time.Time) bool {
	return !r.verifiedFrom.IsZero() && !at.Before(r.verifiedFrom)
}

func (r rule) outcomeOf(a probe.Attempt) outcome {
	if succeeded(a.StatusCode, a.ErrorType, r.target.Expect) {
		return outcomeOpened
	}
	at, err := time.Parse(time.RFC3339, a.At)
	if connectFailed(a.ErrorType) && err == nil && r.inside(at) {
		return outcomeInside
	}
	if a.ErrorType != "" || a.StatusCode/100 != 4 {
		return outcomeFailed
	}
	if r.verifiedFrom.IsZero() || (err == nil && !r.verified(at)) {
		return outcomeUnverified
	}
	return outcomeFailed
}

// countsOf 一格里几次没打开、几次不知道好不好（有回应但说不准，或从集群里面连不上）。这一格里才开始算数的（刚填好检查地址、第一次打开成功），4xx 都不算没打开
func (r rule) countsOf(b probe.Bucket) (failed, unverified int64) {
	good := b.Class2
	if r.target.Expect == probe.Expect2xx3xx {
		good += b.Class3
	}
	failed = max(0, b.Count-good)
	if at, err := time.Parse(time.RFC3339, b.At); err == nil {
		if !r.verified(at) {
			unverified = min(b.Class4, failed)
		}
		if r.inside(at) {
			unverified = min(unverified+b.Errors, failed)
		}
	}
	return failed - unverified, unverified
}

// current 最近几次（新 → 旧）里按现在的检查地址打的那些：刚改过检查地址时，旧地址的结果不说明新地址打不打得开
func (r rule) current(l *probe.HostLatest) []probe.Attempt {
	if l == nil {
		return nil
	}
	for i, a := range l.Attempts {
		if a.Path != "" && a.Path != r.target.Path {
			return l.Attempts[:i]
		}
	}
	return l.Attempts
}

// consecutiveFailures 从最近一次往回数，连续几次没打开
func (r rule) consecutiveFailures(attempts []probe.Attempt) int {
	return r.consecutive(attempts, outcomeFailed)
}

// consecutive 从最近一次往回数，连续几次都是 want
func (r rule) consecutive(attempts []probe.Attempt, want outcome) int {
	n := 0
	for _, a := range attempts {
		if r.outcomeOf(a) != want {
			break
		}
		n++
	}
	return n
}

// ruleSet 一个集群各域名的规则要用的：配置、第一次打开成功的时刻、历史读到没有
type ruleSet struct {
	stored   map[string]*database.ProbeTarget
	openedAt map[string]time.Time
	history  historyReading
	outside  map[string]*database.ProbeOutside
	// connectFailing 最近一次就是没连上的域名：只有它们才谈得上「从里面打不开」
	connectFailing map[string]bool
	reach          reach
	knowsReach     bool // 假 = 没接上，连不上一律算打不开
}

// withInside 补上从集群里面连不上时怎么算
func (rs ruleSet) withInside(host string, r rule) rule {
	r.outside = rs.outside[host]
	if !rs.connectFailing[host] {
		return r
	}
	_, opened := rs.openedAt[host]
	_, answered := rs.reach.answered[host]
	switch {
	case rs.knowsReach && !opened && !answered && !rs.reach.unread[host]:
		r.insideFrom = fromStart
	case r.outside != nil:
		r.insideFrom = r.outside.ConfirmedAt
	case rs.knowsReach && !opened && rs.reach.unread[host]:
		r.reachUnread = true
	}
	return r
}

// of 一个域名的规则
func (rs ruleSet) of(host string) rule { return rs.withInside(host, rs.answered(host)) }

// answered 收到了回应的怎么算
func (rs ruleSet) answered(host string) rule {
	r := rule{target: effectiveTarget(host, rs.stored)}
	row := rs.stored[host]
	r.configured = row != nil
	opened, recorded := rs.openedAt[host]
	switch {
	case !recorded && rs.history != historyRead: // 不知道以前打没打开成功过
		if r.configured || rs.history == historyGivenUp {
			r.verifiedFrom = fromStart
		} else {
			r.unread = true
		}
		return r
	case recorded:
		r.verifiedFrom = opened
	}
	if row != nil && (r.verifiedFrom.IsZero() || row.UpdatedAt.Before(r.verifiedFrom)) {
		r.verifiedFrom = row.UpdatedAt
		if r.verifiedFrom.IsZero() {
			r.verifiedFrom = fromStart
		}
	}
	return r
}
