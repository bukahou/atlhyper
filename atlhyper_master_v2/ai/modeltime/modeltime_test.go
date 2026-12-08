package modeltime

import (
	"strings"
	"testing"
	"time"
)

func tokyo(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// 交给模型的时刻：换到显示时区、带数字偏移（UTC 也写 +00:00，不写 Z）
func TestStamp(t *testing.T) {
	at := time.Date(2026, 12, 7, 13, 10, 14, 0, time.UTC)
	if got := Stamp(at, tokyo(t)); got != "2026-12-07T22:10:14+09:00" {
		t.Errorf("东京：%s", got)
	}
	if got := Stamp(at, nil); got != "2026-12-07T13:10:14+00:00" {
		t.Errorf("没设时区按 UTC、写数字偏移：%s", got)
	}
	if Stamp(time.Time{}, tokyo(t)) != "" {
		t.Error("零值写空串")
	}
}

// 工具返回与上下文里的 RFC 3339 时间一律换到显示时区（小数秒保留）；别的不动；换过的再换一次不变
func TestLocalize(t *testing.T) {
	loc := tokyo(t)
	in := `{"startedAt":"2026-12-07T13:10:14Z","span":"2026-12-07T13:10:14.25Z","local":"2026-12-07T05:10:14-08:00","id":"inc-2026-12-07","port":"8080","clock":"13:10"}`
	got := Localize(in, loc)
	for _, want := range []string{`"startedAt":"2026-12-07T22:10:14+09:00"`, `"span":"2026-12-07T22:10:14.25+09:00"`, `"local":"2026-12-07T22:10:14+09:00"`,
		`"id":"inc-2026-12-07"`, `"port":"8080"`} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %s：%s", want, got)
		}
	}
	if strings.Contains(got, "Z\"") {
		t.Errorf("还有 UTC 的 Z：%s", got)
	}
	if Localize(got, loc) != got {
		t.Error("换过的再换一次不变")
	}
	if Localize("一共 3 次，第 2 次在 2026-12-07T13:10:14Z。", loc) != "一共 3 次，第 2 次在 2026-12-07T22:10:14+09:00。" {
		t.Error("话里的时间也换")
	}
}

// 上下文开头写一次「时间都是哪个时区」
func TestZoneNote(t *testing.T) {
	at := time.Date(2026, 12, 7, 13, 10, 14, 0, time.UTC)
	if got := ZoneNote(tokyo(t), at); got != "Asia/Tokyo（UTC+09:00）" {
		t.Errorf("%s", got)
	}
	if got := ZoneNote(nil, at); got != "UTC（UTC+00:00）" {
		t.Errorf("%s", got)
	}
}
