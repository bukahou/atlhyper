package sustained

import "time"

// episode 一个服务的一种，从开始比平时差到好了为止
type episode struct {
	since, lastWorse, judged time.Time
	seen                     time.Time // 头一次看出来是什么时候（since 可以早得多）
	// blind 数据在来、却连着判不了多久了（请求太少、归零之后要重新数）；blindAt 上一次判不了的时刻
	blind     time.Duration
	blindAt   time.Time
	bad       float64 // 攒下的坏的
	confirmed bool
	near      time.Time // 从什么时候起回到平时附近
	quiet     bool      // 好了（还没忘）
	held      bool
	easing    bool // 在好转：没有新的坏的进来（easing.go），或已经回到线以下
	explained bool // 是被调用的服务带的、请求挪走了等：不报
	ownFault  bool // 被调用的早就坏着、没再变差，它后来才坏：是它自己的事
	told      bool // 报过了
	last      verdict
	worst     float64 // 比平时多出来最多的时候多了多少（verdict.extra）
	usual     *usual
	usualFor  int64 // usual 是按哪个整点算的
	// accepted 人把这一段认作了新的平时；beyond 比认下的还差很多的那一段（accepted.go）
	accepted *acceptedLevel
	beyond   *episode
	// relapse 好了之后又过线的那一段，照新的一样要够久、够数才算又差了；again 上一次又差了是从什么时候起（零 = 没有过）
	relapse *episode
	again   time.Time
	// extras 最近一天里每五分钟比平时多了多少（verdict.extra），从早到晚
	extras []extraAt
}

type extraAt struct {
	at    time.Time
	extra float64
}

// noteExtra 五分钟记一次
func (e *episode) noteExtra(extra float64, now time.Time) {
	if n := len(e.extras); n > 0 && now.Sub(e.extras[n-1].at) < recentSpan {
		return
	}
	for len(e.extras) > 0 && now.Sub(e.extras[0].at) > 24*time.Hour {
		e.extras = e.extras[1:]
	}
	e.extras = append(e.extras, extraAt{now, extra})
}

// worsenedSince at 之后又差了一截（多出来的到了那时候的 worsenedTimes 倍）；那时候的已经不记得时照旧算是
func (e *episode) worsenedSince(at time.Time) bool {
	if len(e.extras) == 0 || e.extras[0].at.After(at) {
		return true
	}
	then, now := 0.0, 0.0
	for _, one := range e.extras {
		if one.at.After(at) {
			now = max(now, one.extra)
		} else {
			then = one.extra
		}
	}
	return then > 0 && now >= worsenedTimes*then
}

// begun 报出来的这一段从什么时候起：好过又差的，从又差的时候起
func (e *episode) begun() time.Time {
	if !e.again.IsZero() {
		return e.again
	}
	return e.since
}

// step 走一步；e 为 nil 时没有在变差。返回 nil = 好了或不算
func (e *episode) step(v verdict, now time.Time) *episode {
	if e == nil {
		if !v.ok || !v.worse {
			return nil
		}
		since := now
		if !v.since.IsZero() {
			since = v.since
		}
		e = &episode{since: since, seen: now, lastWorse: now, judged: now}
	}
	e.held = !v.ok
	if !v.ok {
		if !e.blindAt.IsZero() {
			e.blind += min(now.Sub(e.blindAt), readingGap) // 中间断着没来数据的那一段不算判不了
		}
		if e.blindAt = now; e.blind > blindFor && e.accepted == nil {
			return nil
		}
		return e
	}
	e.blind, e.blindAt = 0, time.Time{}
	if v.badSum != nil {
		e.bad = *v.badSum
	} else if passed := now.Sub(e.judged); !e.judged.IsZero() && passed > 0 {
		e.bad += v.badPerSecond * min(passed, readingGap).Seconds()
	}
	e.judged, e.last = now, v
	e.noteExtra(v.extra, now)
	if v.worse {
		e.lastWorse, e.worst = now, max(e.worst, v.extra)
	}
	e.easing = !v.worse || v.easing
	if !e.confirmed {
		if now.Sub(e.lastWorse) > dipFor {
			return nil
		}
		from := e.since
		if v.look != nil && v.hold > 0 { // 看出来之前轻轻差着的那一阵不算进要等的：最近 5 分钟的合计过线，最多晚 5 分钟；看出来之后至少再看 dipFor
			from, v.late = later(from, e.seen.Add(-recentSpan)), 0
			v.hold = max(v.hold, e.seen.Add(dipFor).Sub(from))
		}
		e.confirmed = !e.easing && now.Sub(from) >= v.hold-v.late && v.enough(e.bad)
		return e
	}
	near := v.near && !(v.idle && e.accepted != nil) // 平时这时候也没人用，说明不了它回来了
	switch {
	case near && e.near.IsZero():
		e.near = now
		if v.look != nil && v.look.Settled && v.look.To.After(e.since) {
			e.near = v.look.To // 从真的好了的那一刻算
		}
	case !near:
		e.near = time.Time{}
	}
	if e.quiet {
		if e.relapse = e.relapse.step(v, now); e.relapse != nil && e.relapse.confirmed {
			e.again, e.quiet, e.relapse = e.relapse.since, false, nil
		}
	}
	if !e.near.IsZero() {
		if now.Sub(e.near) >= forgetAfter {
			return nil
		}
		if now.Sub(e.near) >= settledFor {
			e.quiet = true
		}
	}
	return e
}
