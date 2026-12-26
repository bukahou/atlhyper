package model

import "time"

// WatchedWithin 从什么时候开始看（started，零值 = 不知道）落在 from 之后时给出那一刻（RFC 3339，UTC），否则为 nil：
// from 起一直在看的不用说。「没有变更」「没有事件」这类话要先看它
func WatchedWithin(started, from time.Time) *string {
	if started.IsZero() || !started.After(from) {
		return nil
	}
	at := started.UTC().Format(time.RFC3339)
	return &at
}
