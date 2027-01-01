package tools

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/model_v3/command"
)

// 绝对时间段（「看 17:30 到 17:45 的报错」）的边界：一段最长多久、最早到多久以前（ClickHouse 只留 7 天）、结束最晚超过现在多少
const (
	maxAbsoluteSpan    = 24 * time.Hour
	absoluteRetention  = command.TelemetryRetention
	absoluteFutureSkew = time.Minute
)

// absoluteRange 模型给的 start / end（RFC 3339，带偏移）→ UTC 的一段；越界写明边界（模型据此改）。
// maxSpan 是这类查询一段最长多久（日志与链路 24 小时，错误分组与错误页同一个 7 天）
func absoluteRange(start, end string, maxSpan time.Duration, now time.Time) (from, to time.Time, err error) {
	return absoluteRangeWithin(start, end, maxSpan, absoluteRetention, now)
}

// absoluteRangeWithin 同 absoluteRange，最早到 kept 以前：主控存着的历史留得更久
func absoluteRangeWithin(start, end string, maxSpan, kept time.Duration, now time.Time) (from, to time.Time, err error) {
	if (start == "") != (end == "") {
		return time.Time{}, time.Time{}, fmt.Errorf("%w：start 与 end 要成对给", toolkit.ErrInvalidParams)
	}
	if from, err = time.Parse(time.RFC3339, start); err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("%w：start 要是带时区偏移的 RFC 3339 时间（如 2026-12-04T17:30:00+09:00），收到 %q", toolkit.ErrInvalidParams, start)
	}
	if to, err = time.Parse(time.RFC3339, end); err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("%w：end 要是带时区偏移的 RFC 3339 时间，收到 %q", toolkit.ErrInvalidParams, end)
	}
	from, to = from.UTC(), to.UTC()
	switch {
	case !from.Before(to):
		return time.Time{}, time.Time{}, fmt.Errorf("%w：start 要早于 end", toolkit.ErrInvalidParams)
	case to.Sub(from) > maxSpan:
		return time.Time{}, time.Time{}, fmt.Errorf("%w：一段最长 %s", toolkit.ErrInvalidParams, spanText(maxSpan))
	case from.Before(now.Add(-kept)):
		return time.Time{}, time.Time{}, fmt.Errorf("%w：最早只能查到 %s 以前（数据只留这么久）", toolkit.ErrInvalidParams, spanText(kept))
	case to.After(now.Add(absoluteFutureSkew)):
		return time.Time{}, time.Time{}, fmt.Errorf("%w：end 不能晚于现在", toolkit.ErrInvalidParams)
	}
	return from, to, nil
}

// absoluteOrSince since 与 start / end 只给一种；都不给时最近 def
func absoluteOrSince(since, start, end string, def, maxSpan time.Duration, now time.Time) (from, to time.Time, err error) {
	if since != "" && (start != "" || end != "") {
		return time.Time{}, time.Time{}, fmt.Errorf("%w：since 与 start / end 只给一种", toolkit.ErrInvalidParams)
	}
	if start != "" || end != "" {
		return absoluteRange(start, end, maxSpan, now)
	}
	span := def
	if since != "" {
		if span, err = command.ParseSince(since); err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("%w：%v", toolkit.ErrInvalidParams, err)
		}
		if span > maxSpan {
			return time.Time{}, time.Time{}, fmt.Errorf("%w：最长 %s", toolkit.ErrInvalidParams, spanText(maxSpan))
		}
	}
	to = now.UTC().Truncate(time.Minute)
	return to.Add(-span), to, nil
}

// commandWindow 日志、链路的查询窗口：给了 start / end 时是那一段（UTC），否则最近 since（默认 defaultSince）
func commandWindow(since, start, end string, now time.Time) (command.TimeWindow, error) {
	if since != "" && (start != "" || end != "") {
		return command.TimeWindow{}, fmt.Errorf("%w：since 与 start / end 只给一种", toolkit.ErrInvalidParams)
	}
	if start == "" && end == "" {
		return command.TimeWindow{Since: orDefaultString(since, defaultSince)}, nil
	}
	from, to, err := absoluteRange(start, end, maxAbsoluteSpan, now)
	if err != nil {
		return command.TimeWindow{}, err
	}
	return command.TimeWindow{StartTime: from.Format(time.RFC3339), EndTime: to.Format(time.RFC3339)}, nil
}

func spanText(d time.Duration) string {
	if d >= 48*time.Hour && d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%d 天", int(d.Hours()/24))
	}
	return fmt.Sprintf("%d 小时", int(d.Hours()))
}
