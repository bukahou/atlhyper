package scripts

import (
	"slices"
	"time"
)

const (
	// MinRuns 跑过几次才判
	MinRuns = 3
	// recentGaps 平时隔多久看最近几次的
	recentGaps = 9
	// tooRare 隔得比这更久的不判：几个月才攒得出几次，每月一次的每次隔的天数还不一样
	tooRare = 8 * 24 * time.Hour
	// quickEnough 隔这么短的不用先看满一天：几分钟一次的一般不分白天夜里
	quickEnough = 5 * time.Minute
	// jitter 隔的时间差这么点不算不一样
	jitter = 2 * time.Minute

	day  = 24 * time.Hour
	week = 7 * day
	// breaksKept 间断留多久：要看得到上个星期同一时候的
	breaksKept = 15 * day
	maxBreaks  = 100
)

// 过了该跑的时刻再等多久才算没跑：平时间隔的一半，最少、最多各有界
const (
	MinGrace = 10 * time.Minute
	MaxGrace = 6 * time.Hour
)

// Judging 现在判不判它没按时跑，不判是为什么
type Judging string

const (
	JudgingOn        Judging = "on"
	JudgingFewRuns   Judging = "few_runs"      // 跑过的次数还不够
	JudgingIrregular Judging = "irregular"     // 隔的时间忽长忽短
	JudgingRare      Judging = "rare"          // 隔得太久
	JudgingFirstDay  Judging = "first_day"     // 还没看满一天：夜里可能本来就不跑
	JudgingWeekend   Judging = "first_weekend" // 头一个周末：周末可能本来就不跑
	JudgingPaused    Judging = "paused"        // 定时器停着
	JudgingQuiet     Judging = "quiet"         // 有人让它不提醒
	JudgingBuiltin   Judging = "builtin"       // 系统自带的：很多会随机往后挪、或攒到开机才跑
	JudgingNoReading Judging = "no_reading"    // 现在没有它的数据
)

// span 从什么时候到什么时候
type span struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

func (s span) length() time.Duration { return s.To.Sub(s.From) }

// rhythm 从最近几次推出来的：平时隔多久
type rhythm struct {
	judging Judging       // JudgingOn 或推不出来的几种
	every   time.Duration // 平时隔多久；跑过的次数不够时为 0
	longest time.Duration // 平时范围里最长的一次
	latest  time.Duration // 最近的一次隔了多久；比平时久的按至少一天算（见 next）
	last    time.Time     // 按时跑的最近一次（见 scheduled）
	quick   bool          // 不用先看满一天
	breaks  []span        // 比平时长出一截的间断，旧的在前
}

// history 推要用的
type history struct {
	starts  []time.Time // 各次开始，旧的在前
	breaks  []span      // 早先的间断（starts 里已经没有的）
	off     []span      // 机器没有声音的几段
	byTimer bool        // systemd 触发的：手工启动的不在 starts 里
}

// scheduled 看上去是按时间表跑的那几次。cron 都在整分钟开始，手工试跑的几乎不会；整分钟的够判了就只看它们，
// 免得刚装上时手工连跑几次，被当成几分钟一次
func (h history) scheduled() (starts []time.Time, exact bool) {
	if h.byTimer {
		return h.starts, true
	}
	var onMinute []time.Time
	for _, s := range h.starts {
		if s.Second() <= 5 {
			onMinute = append(onMinute, s)
		}
	}
	if len(onMinute) >= MinRuns {
		return onMinute, true
	}
	return h.starts, false
}

// rhythmOf 平时多久跑一次
func rhythmOf(h history) rhythm {
	starts, exact := h.scheduled()
	r := rhythm{judging: JudgingFewRuns, breaks: h.breaks}
	if len(starts) == 0 {
		return r
	}
	r.last = starts[len(starts)-1]
	var gaps []span
	for i := 1; i < len(starts); i++ {
		if g := (span{starts[i-1], starts[i]}); !touches(g, h.off) {
			gaps = append(gaps, g)
		}
	}
	if len(gaps) < MinRuns-1 {
		return r
	}
	lengths := make([]time.Duration, 0, recentGaps)
	for _, g := range gaps[max(0, len(gaps)-recentGaps):] {
		lengths = append(lengths, g.length())
	}
	slices.Sort(lengths)
	r.every = lengths[(len(lengths)-1)/2]
	atMost, atLeast := max(r.every*3/2, r.every+jitter), min(r.every*2/3, r.every-jitter)
	if g := gaps[len(gaps)-1]; g.To.Equal(r.last) && g.length() > atMost {
		r.latest = max(g.length(), day)
	}
	short := 0
	for _, l := range lengths {
		if l <= atMost {
			r.longest = l
		}
		if l < atLeast {
			short++
		}
	}
	for _, g := range gaps {
		if g.length() > atMost && !slices.ContainsFunc(r.breaks, func(b span) bool { return b.From.Equal(g.From) }) {
			r.breaks = append(r.breaks, g)
		}
	}
	r.breaks = tidyBreaks(r.breaks, r.last)
	r.quick = exact && r.every <= quickEnough
	odd := 0
	for _, b := range r.breaks {
		if !b.repeated(r.breaks, r.every) {
			odd++
		}
	}
	switch {
	case r.every > tooRare:
		r.judging = JudgingRare
	case short*4 > len(lengths), odd*5 > len(gaps):
		r.judging = JudgingIrregular
	default:
		r.judging = JudgingOn
	}
	return r
}

func touches(s span, others []span) bool {
	return slices.ContainsFunc(others, func(o span) bool { return o.From.Before(s.To) && o.To.After(s.From) })
}

// tidyBreaks 按先后排好，太久以前的、太多的不留
func tidyBreaks(breaks []span, last time.Time) []span {
	breaks = slices.DeleteFunc(slices.Clone(breaks), func(b span) bool { return last.Sub(b.From) > breaksKept })
	slices.SortFunc(breaks, func(a, b span) int { return a.From.Compare(b.From) })
	return breaks[max(0, len(breaks)-maxBreaks):]
}

// samePhase 两个时刻隔的是不是整数个 period：前后差一点算一样。差的里面要容得下夏令时挪的一小时
func samePhase(a, b time.Time, period, every time.Duration) bool {
	off := a.Sub(b).Abs() % period
	return min(off, period-off) <= min(max(every/2, 70*time.Minute), 3*time.Hour)
}

// repeated 这个间断别的日子同一时候也有过：夜里、周末本来就不跑的那种
func (b span) repeated(all []span, every time.Duration) bool {
	return slices.ContainsFunc(all, func(o span) bool { return !o.From.Equal(b.From) && samePhase(b.From, o.From, day, every) })
}

// watching 看它的情况
type watching struct {
	since time.Time // 知道的最早一次什么时候开始：从那以后的都看到了
	now   time.Time // 最近一次看到它是什么时候（那台机器的时钟）
	last  time.Time // 最近一次开始，手工跑的也算
	back  time.Time // 机器最近一次开机、又有声音；不知道为零
}

// expectation 下一次该什么时候跑
type expectation struct {
	judging  Judging
	expected time.Time // 该跑的时刻；不判时为零
	late     bool
}

// expect 按平时的隔法，下一次该什么时候跑、现在晚没晚
func (r rhythm) expect(w watching) expectation {
	if r.judging != JudgingOn {
		return expectation{judging: r.judging}
	}
	from := r.last
	expected := r.next(from, w.since)
	if w.last.After(from) && !w.last.Before(expected.Add(-r.grace())) { // 该跑的那一次由人手工补上了：从补的那一次算
		from = w.last
		expected = r.next(from, w.since)
	}
	if w.back.After(from) { // 该跑的那一刻机器可能关着：回来之后再给它一轮
		expected = later(expected, w.back.Add(r.longest))
	}
	if r.every < 3*day {
		weekend, during := unlearnedWeekend(w.since, w.now)
		if during {
			return expectation{judging: JudgingWeekend}
		}
		if weekend.After(from) {
			expected = later(expected, weekend.Add(max(r.longest, day)))
		}
	}
	late := w.now.After(expected.Add(r.grace()))
	if !late && r.firstDay(from, w.since) {
		return expectation{judging: JudgingFirstDay}
	}
	return expectation{judging: JudgingOn, expected: expected, late: late}
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// firstDay from 是看到它的头一天里的一次：前一天同一时候怎样还没有看到过，夜里可能本来就不跑
func (r rhythm) firstDay(from, since time.Time) bool {
	return !r.quick && r.every < day && from.Sub(since) < day
}

func (r rhythm) grace() time.Duration { return min(max(r.every/2, MinGrace), MaxGrace) }

// next from 这一次之后平时什么时候再跑：上个星期同一时候间断过的照那一次；还没看满一个星期的，看前几天同一时候的。
// 最近一次隔得比平时久的，下一次也先等那么久：改了时间表的只报一次。头一天里的，等满一天再说
func (r rhythm) next(from, since time.Time) time.Time {
	period := week
	if from.Sub(since) < week {
		period = day
	}
	wait := max(r.longest, r.latest)
	if r.firstDay(from, since) {
		wait = max(wait, day)
	}
	for _, b := range r.breaks {
		if b.From.Before(from) && samePhase(from, b.From, period, r.every) {
			wait = max(wait, b.length())
		}
	}
	return from.Add(wait)
}

// unlearnedWeekend 还没有完整看过一个周末时：now 在不在一个周末里；不在时给出这期间刚过去的那个周末是什么时候结束的。
// 机器在哪个时区不知道，按最早到最晚的都算进去
func unlearnedWeekend(since, now time.Time) (ended time.Time, during bool) {
	const friday, monday = 10 * time.Hour, 12 * time.Hour // 星期五 10:00 到星期一 12:00（UTC）
	midnight := now.UTC().Truncate(day)
	begins := midnight.AddDate(0, 0, -int(midnight.Weekday()+2)%7).Add(friday) // 最近的一个星期五
	if begins.After(now) {
		begins = begins.Add(-week)
	}
	ends := begins.Add(3*day - friday + monday)
	switch {
	case !since.After(begins.Add(-week)): // 上一个周末从头看到了尾
		return time.Time{}, false
	case now.Before(ends):
		return time.Time{}, true
	case !since.After(begins): // 刚过去的这一个从头看到了尾：下一个就知道了
		return ends, false
	case since.Before(ends):
		return ends, false
	}
	return time.Time{}, false
}
