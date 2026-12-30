package scripts

import (
	"slices"
	"testing"
	"time"
)

// 一种时间表：给出从 from 到 to 之间各次在什么时候跑
type schedule func(from, to time.Time) []time.Time

// every 每隔 step 看一次，keep 说要跑的才跑；loc 是那台机器的时区
func every(step time.Duration, loc *time.Location, keep func(t time.Time) bool) schedule {
	return func(from, to time.Time) []time.Time {
		var out []time.Time
		for t := from.Truncate(step); t.Before(to); t = t.Add(step) {
			if local := t.In(loc); !t.Before(from) && keep(local) {
				out = append(out, t)
			}
		}
		return out
	}
}

func always(time.Time) bool { return true }

func at(hours ...int) func(time.Time) bool {
	return func(t time.Time) bool { return t.Minute() == 0 && slices.Contains(hours, t.Hour()) }
}

func workday(t time.Time) bool { return t.Weekday() != time.Sunday && t.Weekday() != time.Saturday }

func both(a, b func(time.Time) bool) func(time.Time) bool {
	return func(t time.Time) bool { return a(t) && b(t) }
}

func working(t time.Time) bool { return t.Hour() >= 9 && t.Hour() < 18 }

// player 照时间表一次一次放给 rhythm 看，像 book 那样只留最近的几次
type player struct {
	starts []time.Time
	breaks []span
	off    []span
	timer  bool
	since  time.Time // 从什么时候开始放
	first  time.Time // 看到的头一次
}

func (p *player) ran(at time.Time) {
	if len(p.starts) == 0 {
		p.first = at
	}
	p.starts = append(p.starts, at)
	p.starts = p.starts[max(0, len(p.starts)-keptRuns):]
	p.breaks = p.rhythm().breaks
}

func (p *player) rhythm() rhythm {
	return rhythmOf(history{starts: p.starts, breaks: p.breaks, off: p.off, byTimer: p.timer})
}

func (p *player) expect(now time.Time) expectation {
	w := watching{since: p.first, now: now}
	if len(p.starts) > 0 {
		w.last = p.starts[len(p.starts)-1]
	}
	if len(p.off) > 0 {
		w.back = p.off[len(p.off)-1].To
	}
	return p.rhythm().expect(w)
}

var (
	utc   = time.UTC
	east  = time.FixedZone("+13", 13*3600)
	west  = time.FixedZone("-11", -11*3600)
	begin = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC) // 星期一
)

// schedules 照着跑、从来不缺的各种时间表
func schedules() map[string]schedule {
	return map[string]schedule{
		"每分钟":        every(time.Minute, utc, always),
		"每小时":        every(time.Hour, utc, always),
		"每 6 小时":     every(6*time.Hour, utc, always),
		"每天两次，隔得不一样": every(time.Hour, utc, at(8, 18)),
		"每天":         every(time.Hour, utc, at(3)),
		"每天，东边":      every(time.Hour, east, at(1)),
		"工作日每天":      every(time.Hour, utc, both(at(3), workday)),
		"工作日每天，东边":   every(time.Hour, east, both(at(1), workday)),
		"工作日每天，西边":   every(time.Hour, west, both(at(23), workday)),
		"上班时间每小时":    every(time.Hour, utc, both(working, workday)),
		"上班时间每小时，东边": every(time.Hour, east, both(working, workday)),
		"上班时间每小时，西边": every(time.Hour, west, both(working, workday)),
		"上班时间每十分钟":   every(10*time.Minute, east, both(working, workday)),
		"夜里不跑":       every(30*time.Minute, east, func(t time.Time) bool { return t.Hour() >= 6 }),
		"每天一小时里跑几次":  every(10*time.Minute, utc, func(t time.Time) bool { return t.Hour() == 2 }),
		"每星期一次":      every(time.Hour, utc, both(at(4), func(t time.Time) bool { return t.Weekday() == time.Sunday })),
		"每星期两次":      every(time.Hour, utc, both(at(4), func(t time.Time) bool { return t.Weekday() == time.Tuesday || t.Weekday() == time.Friday })),
		"每月一次":       every(time.Hour, utc, both(at(4), func(t time.Time) bool { return t.Day() == 1 })),
		"每月一号到七号":    every(time.Hour, utc, both(at(4), func(t time.Time) bool { return t.Day() <= 7 })),
	}
}

// 照着时间表跑、一次没缺的，不管从星期几的什么时候开始看，都不说它没按时跑
func TestNeverLateWhenOnSchedule(t *testing.T) {
	for name, runs := range schedules() {
		if name == "每月一号到七号" {
			continue // 见 TestLateOnce_WhenScheduleStops
		}
		for start := 0; start < 14; start++ {
			p := &player{since: begin.Add(time.Duration(start) * 12 * time.Hour).Add(35 * time.Minute)}
			end := p.since.Add(5 * week)
			times, next := runs(p.since, end), 0
			for now := p.since; now.Before(end); now = now.Add(10 * time.Minute) {
				for next < len(times) && !times[next].After(now) {
					p.ran(times[next])
					next++
				}
				if e := p.expect(now); e.late {
					t.Errorf("%s，从 %s 开始看：%s 说晚了，上一次 %s，该在 %s", name, p.since.Format("Mon 15:04"), now.Format("01-02 Mon 15:04"),
						p.starts[len(p.starts)-1].Format("Mon 15:04"), e.expected.Format("01-02 Mon 15:04"))
					break
				}
			}
		}
	}
}

// 停了以后多久说：过了该跑的时刻，再等平时间隔的一半（最少 10 分钟、最多 6 小时）
func TestLate_SaysWhenItStops(t *testing.T) {
	stop := begin.Add(3*week + 2*day + 11*time.Hour + 30*time.Minute) // 第四个星期三 11:30 之后一次都不跑
	for name, tc := range map[string]struct {
		expected string // 该在什么时候跑
		wait     time.Duration
	}{
		"每分钟":        {"Wed 11:30", 10 * time.Minute},
		"每小时":        {"Wed 12:00", 30 * time.Minute},
		"每 6 小时":     {"Wed 12:00", 3 * time.Hour},
		"每天两次，隔得不一样": {"Wed 22:00", 6 * time.Hour},
		"每天":         {"Thu 03:00", 6 * time.Hour},
		"工作日每天":      {"Thu 03:00", 6 * time.Hour},
		"上班时间每小时":    {"Wed 12:00", 30 * time.Minute},
		"每天一小时里跑几次":  {"Thu 02:00", 10 * time.Minute},
		"每星期一次":      {"Sun 04:00", 6 * time.Hour},
		"上班时间每小时，西边": {"Wed 20:00", 30 * time.Minute}, // 那边是早上九点
	} {
		p := &player{since: begin.Add(-time.Hour)}
		for _, at := range schedules()[name](p.since, stop) {
			p.ran(at)
		}
		var said time.Time
		var e expectation
		for now := stop; now.Before(stop.Add(2*week)) && said.IsZero(); now = now.Add(time.Minute) {
			if e = p.expect(now); e.late {
				said = now
			}
		}
		if got := e.expected.Format("Mon 15:04"); got != tc.expected || said.Sub(e.expected) != tc.wait+time.Minute {
			t.Errorf("%s：该在 %s，说晚了是在 %s 之后；要 %s、%s", name, got, said.Sub(e.expected), tc.expected, tc.wait)
		}
	}
}

// 看的时间不够、说不准的不判，说得出为什么
func TestExpect_SaysWhyNot(t *testing.T) {
	monday := begin.Add(13*time.Hour + 5*time.Minute)
	thursday := monday.Add(3 * day)
	runs := func(from time.Time, gaps ...time.Duration) *player {
		p := &player{since: from.Add(-time.Minute), timer: true}
		p.ran(from)
		for _, g := range gaps {
			from = from.Add(g)
			p.ran(from)
		}
		return p
	}
	const h = time.Hour
	for name, tc := range map[string]struct {
		p     *player
		after time.Duration // 最后一次之后多久
		want  Judging
		late  bool
	}{
		"一次都没有":        {&player{since: monday}, h, JudgingFewRuns, false},
		"跑过两次":         {runs(monday, h), 9 * h, JudgingFewRuns, false},
		"每小时，头一天":      {runs(monday, h, h, h), 9 * h, JudgingFirstDay, false},
		"每小时，头一天就停了":   {runs(monday, h, h, h), 25 * h, JudgingOn, true},
		"每五分钟，不用等一天":   {runs(monday, 5*time.Minute, 5*time.Minute), 16 * time.Minute, JudgingOn, true},
		"每五分钟，还没到时候":   {runs(monday, 5*time.Minute, 5*time.Minute), 15 * time.Minute, JudgingOn, false},
		"每天，跑过三次，少了一次": {runs(monday, 24*h, 24*h), 31 * h, JudgingOn, true},
		"每天，头一个周末":     {runs(monday, 24*h, 24*h, 24*h, 24*h), 31 * h, JudgingWeekend, false},
		"忽长忽短":         {runs(monday, h, 5*h, 2*h, 11*h, h, 7*h), 48 * h, JudgingIrregular, false},
		"每月一次":         {runs(monday, 31*24*h, 30*24*h), 40 * 24 * h, JudgingRare, false},
		"每五分钟，头一个周末":   {runs(thursday, 5*time.Minute, 5*time.Minute), 30 * h, JudgingWeekend, false},
	} {
		last := monday
		if n := len(tc.p.starts); n > 0 {
			last = tc.p.starts[n-1]
		}
		if e := tc.p.expect(last.Add(tc.after)); e.judging != tc.want || e.late != tc.late {
			t.Errorf("%s：%s 晚了 %v，要 %s %v", name, e.judging, e.late, tc.want, tc.late)
		}
	}
}

// 刚装上时手工连跑几次，不当成几分钟一次；之后照时间表跑的够了，手工跑的不算在平时里
func TestManualRuns(t *testing.T) {
	p := &player{since: begin.Add(10 * time.Hour)}
	for _, minutes := range []int{0, 5, 10, 15} {
		p.ran(p.since.Add(time.Duration(minutes)*time.Minute + 27*time.Second))
	}
	nightly := schedules()["每天"](p.since, begin.Add(4*day))
	for now := p.since.Add(16 * time.Minute); now.Before(begin.Add(4 * day)); now = now.Add(10 * time.Minute) {
		for len(nightly) > 0 && !nightly[0].After(now) {
			p.ran(nightly[0].Add(time.Second)) // cron 晚一两秒开始
			nightly = nightly[1:]
		}
		if e := p.expect(now); e.late {
			t.Fatalf("%s 说晚了", now)
		}
	}
	if r := p.rhythm(); r.every != day {
		t.Errorf("平时每 %s 一次", r.every)
	}
}

// 该跑的那一次没跑，人手工补了：不算晚了，下一次从补的那一次算
func TestManualRun_MakesUp(t *testing.T) {
	p := &player{since: begin}
	for d := range 4 {
		p.ran(begin.Add(time.Duration(d)*day + 3*time.Hour + time.Second))
	}
	friday := begin.Add(4 * day) // 上午 10 点以后算周末，不判
	missed, now := *p, friday.Add(9*time.Hour+50*time.Minute)
	if e := missed.expect(now); !e.late {
		t.Errorf("没有补跑的要说晚了：%+v", e)
	}
	p.ran(friday.Add(5*time.Hour + 27*time.Second))
	if e := p.expect(now); e.late {
		t.Errorf("补跑过了还说晚了：%+v", e)
	}
}

// 机器关着的那一段不算：关着时该跑的那几次不补，开机之后再给它一轮
func TestMachineWasOff(t *testing.T) {
	stop := begin.Add(2*week + 2*day)
	p := &player{since: begin.Add(-time.Hour)}
	for _, at := range schedules()["每天"](p.since, stop) {
		p.ran(at)
	}
	off := span{stop.Add(2 * time.Hour), stop.Add(6 * time.Hour)} // 该跑的 03:00 关着
	p.off = []span{off}
	if e := p.expect(off.To.Add(20 * time.Hour)); e.late {
		t.Errorf("关着的时候错过的：%+v", e)
	}
	if e := p.expect(off.To.Add(day + 7*time.Hour)); !e.late {
		t.Errorf("开机之后一天多还没跑：%+v", e)
	}
	// 每天夜里关机、白天每小时跑一次的：关着的几段不算在平时里，开机之后也不说晚
	p = &player{since: begin}
	for d := range 20 {
		morning := begin.Add(time.Duration(d) * day).Add(9 * time.Hour)
		for hour := range 10 {
			now := morning.Add(time.Duration(hour) * time.Hour)
			if e := p.expect(now.Add(-time.Minute)); e.late {
				t.Fatalf("第 %d 天 %s 说晚了：%+v", d, now, e)
			}
			p.ran(now)
		}
		p.off = append(p.off, span{morning.Add(9*time.Hour + 20*time.Minute), morning.Add(day - 10*time.Minute)})
	}
	if r := p.rhythm(); r.judging != JudgingOn || r.every != time.Hour || len(r.breaks) != 0 {
		t.Errorf("%+v", r)
	}
}

// 改了时间表的只说一次，之后照新的算；一整段时间不跑的（每月头几天才跑）也只说一次
func TestLateOnce_WhenScheduleStops(t *testing.T) {
	count := func(times []time.Time, since, end time.Time) (said int) {
		p, late, next := &player{since: since}, false, 0
		for now := since; now.Before(end); now = now.Add(10 * time.Minute) {
			for next < len(times) && !times[next].After(now) {
				p.ran(times[next])
				next++
			}
			if e := p.expect(now); e.late != late {
				if late = e.late; late {
					said++
				}
			}
		}
		return said
	}
	change, end := begin.Add(2*week+day+10*time.Hour), begin.Add(5*week)
	hourly, daily := schedules()["每小时"], schedules()["每天"]
	if said := count(append(hourly(begin, change), daily(change, end)...), begin, end); said != 1 {
		t.Errorf("每小时改成每天：说了 %d 次", said)
	}
	if said := count(append(daily(begin, change), hourly(change, end)...), begin, end); said != 0 {
		t.Errorf("每天改成每小时：说了 %d 次", said)
	}
	if said := count(schedules()["每月一号到七号"](begin, begin.Add(9*week)), begin, begin.Add(9*week)); said > 2 {
		t.Errorf("每月头几天才跑：两个月里说了 %d 次", said)
	}
}

// 夏令时挪一小时，上班时间每小时一次的不因此说晚了
func TestDaylightSaving(t *testing.T) {
	summer := begin.Add(2*week + 6*day)
	before, after := every(time.Hour, utc, both(working, workday)), every(time.Hour, time.FixedZone("+1", 3600), both(working, workday))
	p, end := &player{since: begin}, begin.Add(6*week)
	times, next := append(before(begin, summer), after(summer, end)...), 0
	for now := begin; now.Before(end); now = now.Add(10 * time.Minute) {
		for next < len(times) && !times[next].After(now) {
			p.ran(times[next])
			next++
		}
		if e := p.expect(now); e.late {
			t.Fatalf("%s 说晚了：该在 %s", now.Format("01-02 Mon 15:04"), e.expected.Format("01-02 Mon 15:04"))
		}
	}
}

// 头一个周末什么时候算看全了
func TestUnlearnedWeekend(t *testing.T) {
	friday, monday := begin.Add(4*day+10*time.Hour), begin.Add(7*day+12*time.Hour)
	for name, tc := range map[string]struct {
		since, now time.Time
		ended      time.Time
		during     bool
	}{
		"星期五之前":         {monday.Add(-week), friday.Add(-time.Minute), time.Time{}, false},
		"头一个周末里":        {monday.Add(-week), friday, time.Time{}, true},
		"头一个周末刚过":       {monday.Add(-week), monday, monday, false},
		"周末里才开始看，过了":    {friday.Add(day), monday, monday, false},
		"周末里才开始看，下一个周末": {friday.Add(day), friday.Add(week), time.Time{}, true},
		"第二个周末":         {monday.Add(-week), friday.Add(week), time.Time{}, false},
		"周末之后才开始看":      {monday, monday.Add(time.Hour), time.Time{}, false},
	} {
		if ended, during := unlearnedWeekend(tc.since, tc.now); !ended.Equal(tc.ended) || during != tc.during {
			t.Errorf("%s：%v %v，要 %v %v", name, ended, during, tc.ended, tc.during)
		}
	}
}
