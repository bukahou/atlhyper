// Package maintenance 维护时段什么时候生效、盖住哪些对象（纯函数，不读库）。
//
// 判断一起中断算不算计划内（detect/aiops/expected）、不经过事件的两种通知在时段内压不压（notify/notifier/pipeline）、
// 设置页显示的状态与起止（api/convert），都用这里的同一份计算。
package maintenance

import (
	"fmt"
	"slices"
	"time"
	_ "time/tzdata" // 镜像里不一定有系统时区库：内嵌一份，按时区名换算才可用

	"AtlHyper/atlhyper_master/store/database"
)

// MaxDuration 一次最长多久
const MaxDuration = 24 * time.Hour

// 一条时段现在的状态，由时间算出，不落库
const (
	StateActive   = "active"   // 这一刻在时段里
	StateUpcoming = "upcoming" // 还没到（每周的：等下一次）
	StateEnded    = "ended"    // 一次性的已经结束
	StateDisabled = "disabled" // 停用
)

// Occurrence 时段的一次：[StartsAt, EndsAt)，结束时刻本身已不在里面
type Occurrence struct {
	StartsAt, EndsAt time.Time
}

// Contains 这一刻在不在这一次里
func (o Occurrence) Contains(at time.Time) bool {
	return !at.Before(o.StartsAt) && at.Before(o.EndsAt)
}

// containing 从 since 到 now 整段都在里面的那一次；没有为 nil。停用的一律没有。
// 天天设满 24 小时、又碰上当天只有 23 小时的，前后两次会重叠：取结束晚的
func containing(w *database.MaintenanceWindow, since, now time.Time) (*Occurrence, error) {
	if !w.Enabled {
		return nil, nil
	}
	list, err := around(w, now)
	if err != nil {
		return nil, err
	}
	var found *Occurrence
	for _, o := range list {
		if o.Contains(since) && o.Contains(now) {
			found = &o // 按开始的先后排，后面的结束也晚
		}
	}
	return found, nil
}

// Status 现在的状态，与正在进行的那一次（没在进行的：下一次）；已经结束的、停用的没有
func Status(w *database.MaintenanceWindow, now time.Time) (string, *Occurrence, error) {
	if !w.Enabled {
		return StateDisabled, nil, nil
	}
	current, err := containing(w, now, now)
	if err != nil {
		return "", nil, err
	}
	if current != nil {
		return StateActive, current, nil
	}
	list, err := around(w, now)
	if err != nil {
		return "", nil, err
	}
	for _, o := range list {
		if o.StartsAt.After(now) {
			return StateUpcoming, &o, nil
		}
	}
	return StateEnded, nil, nil
}

// around 这一刻前后的各次，按开始的先后：一次性的就是那一次；每周的从前两天（最长 24 小时，跨过午夜的要看前一天，
// 时区与 UTC 又差最多一天）到往后八天（至少含下一次）
func around(w *database.MaintenanceWindow, at time.Time) ([]Occurrence, error) {
	switch w.Kind {
	case database.MaintenanceOnce:
		if w.StartsAt == nil || w.EndsAt == nil {
			return nil, fmt.Errorf("维护时段 %d 没有起止时刻", w.ID)
		}
		return []Occurrence{{StartsAt: *w.StartsAt, EndsAt: *w.EndsAt}}, nil
	case database.MaintenanceWeekly:
		loc, err := LoadTimeZone(w.TimeZone)
		if err != nil {
			return nil, fmt.Errorf("维护时段 %d: %w", w.ID, err)
		}
		hour, minute, err := ParseClock(w.StartTime)
		if err != nil {
			return nil, fmt.Errorf("维护时段 %d: %w", w.ID, err)
		}
		today := at.In(loc)
		var out []Occurrence
		for offset := -2; offset <= 8; offset++ {
			// 日期用 UTC 的日历算：只要年月日与星期，不受当天几点换夏令时影响
			day := time.Date(today.Year(), today.Month(), today.Day()+offset, 0, 0, 0, 0, time.UTC)
			if !slices.Contains(w.Weekdays, day.Weekday()) {
				continue
			}
			start := localInstant(day, hour, minute, loc)
			out = append(out, Occurrence{StartsAt: start, EndsAt: start.Add(time.Duration(w.DurationMinutes) * time.Minute)})
		}
		return out, nil
	}
	return nil, fmt.Errorf("维护时段 %d 的种类认不出: %q", w.ID, w.Kind)
}

// localInstant 当地某天的几点几分是哪一刻，换夏令时那天按 RFC 5545 §3.3.5：
// 当天出现两次的取第一次；不存在的（时钟拨快跳过去的）按拨快之前的时差算，即往后顺延跳过的那段。
// time.Date 对这两种不保证取哪一个，所以自己按前后两种时差算
func localInstant(day time.Time, hour, minute int, loc *time.Location) time.Time {
	wall := day.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	at := func(near time.Time) time.Time {
		_, offset := near.In(loc).Zone()
		return wall.Add(-time.Duration(offset) * time.Second)
	}
	before, after := at(wall.Add(-24*time.Hour)), at(wall.Add(24*time.Hour))
	exists := func(t time.Time) bool {
		l := t.In(loc)
		return l.Day() == day.Day() && l.Hour() == hour && l.Minute() == minute
	}
	switch {
	case exists(before) && exists(after):
		if after.Before(before) {
			return after
		}
		return before
	case exists(after):
		return after
	}
	return before
}

// LoadTimeZone 按 IANA 时区名取时区；空串与 Local 不要（跟着主控所在的机器走，换一台机器就变了）
func LoadTimeZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" {
		return nil, fmt.Errorf("时区名不合规: %q", name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("时区名认不出: %q", name)
	}
	return loc, nil
}

// ParseClock 当地时刻 HH:MM（两位小时、两位分钟）
func ParseClock(text string) (hour, minute int, err error) {
	at, err := time.Parse("15:04", text)
	if err != nil || len(text) != len("15:04") {
		return 0, 0, fmt.Errorf("时刻须为 HH:MM: %q", text)
	}
	return at.Hour(), at.Minute(), nil
}
