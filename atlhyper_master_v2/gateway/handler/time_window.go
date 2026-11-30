package handler

import (
	"errors"
	"net/http"
	"time"
)

// MaxTimeWindow 带时间的查询一次最多看多久
const MaxTimeWindow = 30 * 24 * time.Hour

var (
	errBadTime       = errors.New("from / to 要用 RFC 3339 时间")
	errWindowReverse = errors.New("from 要早于 to")
	errWindowTooLong = errors.New("时间范围最多 30 天")
)

// ParseTimeWindow 读查询参数 from / to（RFC 3339）。都不给时取 [now-defaultWindow, now)；
// 只给 from 时 to = now；只给 to 时 from = to-defaultWindow。返回的时间都是 UTC。
func ParseTimeWindow(r *http.Request, defaultWindow time.Duration, now time.Time) (from, to time.Time, err error) {
	q := r.URL.Query()
	to = now.UTC()
	if s := q.Get("to"); s != "" {
		if to, err = time.Parse(time.RFC3339, s); err != nil {
			return time.Time{}, time.Time{}, errBadTime
		}
		to = to.UTC()
	}
	from = to.Add(-defaultWindow)
	if s := q.Get("from"); s != "" {
		if from, err = time.Parse(time.RFC3339, s); err != nil {
			return time.Time{}, time.Time{}, errBadTime
		}
		from = from.UTC()
	}
	if !from.Before(to) {
		return time.Time{}, time.Time{}, errWindowReverse
	}
	if to.Sub(from) > MaxTimeWindow {
		return time.Time{}, time.Time{}, errWindowTooLong
	}
	return from, to, nil
}
