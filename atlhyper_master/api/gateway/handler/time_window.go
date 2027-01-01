package handler

import (
	"errors"
	"fmt"
	"net/http"
	"time"
)

// MaxTimeWindow 带时间的查询一次最多看多久
const MaxTimeWindow = 30 * 24 * time.Hour

var (
	errBadTime       = errors.New("from / to 要用 RFC 3339 时间")
	errWindowReverse = errors.New("from 要早于 to")
)

// ParseTimeWindow 读查询参数 from / to（RFC 3339）。都不给时取 [now-defaultWindow, now)；
// 只给 from 时 to = now；只给 to 时 from = to-defaultWindow。返回的时间都是 UTC。
func ParseTimeWindow(r *http.Request, defaultWindow time.Duration, now time.Time) (from, to time.Time, err error) {
	return ParseTimeWindowUpTo(r, defaultWindow, MaxTimeWindow, now)
}

// ParseTimeWindowUpTo 同 ParseTimeWindow，最长到 longest：由主控存着的历史回答的能看得更久
func ParseTimeWindowUpTo(r *http.Request, defaultWindow, longest time.Duration, now time.Time) (from, to time.Time, err error) {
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
	if to.Sub(from) > longest {
		return time.Time{}, time.Time{}, fmt.Errorf("时间范围最多 %d 天", longest/(24*time.Hour))
	}
	return from, to, nil
}

// WithFromTo 让只认旧参数（start_time / end_time / time_range）的观测接口也接受 from / to：
// 给了 from 或 to 时按 ParseTimeWindow 核对（RFC 3339、早于、最多 30 天，换成 UTC），
// 再换成 start_time / end_time 交给原处理器（新参数优先，time_range 作废）；格式不对 400 invalid_params
func WithFromTo(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("from") == "" && q.Get("to") == "" {
			next(w, r)
			return
		}
		from, to, err := ParseTimeWindow(r, time.Hour, time.Now())
		if err != nil {
			WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
			return
		}
		q.Del("from")
		q.Del("to")
		q.Del("time_range")
		q.Set("start_time", from.Format(time.RFC3339))
		q.Set("end_time", to.Format(time.RFC3339))
		r2 := r.Clone(r.Context())
		r2.URL.RawQuery = q.Encode()
		next(w, r2)
	}
}
