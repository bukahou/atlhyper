package aiops

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/wording"
)

// 几个数写成话：数照实给，只有一边可比时只写那一边；存库再读回不变
func TestWorseThanUsual_Words(t *testing.T) {
	num := func(v float64) *float64 { return &v }
	since := time.Date(2026, 12, 20, 2, 5, 0, 0, time.UTC)
	for _, c := range []struct {
		usual WorseThanUsual
		want  string
	}{
		{WorseThanUsual{Unit: UsualMs, Now: num(480.4), SameTime: num(240), Days: 7, Earlier: num(8.25)}, "P95 480 毫秒，平时：前 7 天这个时候最高 240 毫秒，变差之前的几小时 8.2 毫秒"},
		{WorseThanUsual{Unit: UsualPercent, Now: num(3), SameTime: num(0.234), Days: 6}, "错误率 3%，平时：前 6 天这个时候最高 0.23%"},
		{WorseThanUsual{Unit: UsualPerMinute, Now: num(0), SameTime: num(75), Days: 7, Earlier: num(90)}, "每分钟请求数 0 个，平时：前 7 天这个时候至少 75 个，变差之前的几小时 90 个"},
		{WorseThanUsual{Unit: UsualPer5Min, Now: num(300), Earlier: num(1)}, "5 分钟的错误日志 300 条，平时：变差之前的几小时 1 条"},
		{WorseThanUsual{Unit: UsualMs}, "P95比平时差"},
	} {
		if got := c.usual.Words(); got != c.want {
			t.Errorf("写成「%s」，应是「%s」", got, c.want)
		}
	}
	u := &WorseThanUsual{Unit: UsualMs, Now: num(480), SameTime: num(240), Days: 7, Since: since}
	if got := u.LastingWordsIn(wording.Of(wording.Chinese), since.Add(25*time.Minute + 40*time.Second), time.Time{}); !strings.HasSuffix(got, "；已经 25 分钟，还没好") {
		t.Errorf("多久了：%s", got)
	}
	back := ParseWorseThanUsual(u.JSON())
	if back == nil || *back.Now != 480 || back.Earlier != nil || !back.Since.Equal(since) {
		t.Errorf("读回：%+v", back)
	}
	if (*WorseThanUsual)(nil).JSON() != "" || ParseWorseThanUsual("") != nil || ParseWorseThanUsual("{") != nil {
		t.Error("没有的、坏的应是空")
	}
}
