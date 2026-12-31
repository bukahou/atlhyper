package slo

import (
	"net/http/httptest"
	"testing"
	"time"

	slomodel "AtlHyper/model_v3/slo"
)

func TestSLOWindowParam(t *testing.T) {
	past := time.Now().Add(-48 * time.Hour).UTC()
	cases := []struct {
		query   string
		want    string
		note    string
		wantErr bool
	}{
		{"", slomodel.DefaultWindow, slomodel.WindowExact, false},
		{"time_range=7d", "7d", slomodel.WindowExact, false},
		{"time_range=1d", "", "", true}, // 不是预先算好的窗口：报错，不悄悄换成实时数据
		{"time_range=30d", "30d", slomodel.WindowExact, false},
		{"time_range=60d", "", "", true},
		// 顶栏的时间范围：由后端换成预先算好的一档，并说明怎么换的
		{"since=7d", "7d", slomodel.WindowExact, false},
		{"since=15m", "1h", slomodel.WindowRounded, false},
		{"since=30d", "30d", slomodel.WindowExact, false},
		{"since=90d", "90d", slomodel.WindowExact, false},
		{"since=365d", "90d", slomodel.WindowLongest, false},
		{"from=" + past.Add(-18*24*time.Hour).Format(time.RFC3339) + "&to=" + time.Now().UTC().Format(time.RFC3339), "30d", slomodel.WindowRounded, false},
		{"from=" + past.Add(-78*24*time.Hour).Format(time.RFC3339) + "&to=" + time.Now().UTC().Format(time.RFC3339), "90d", slomodel.WindowRounded, false},
		// 自己选的 30 天：选定之后终点就停在那一刻，过几个小时还是这一档，不换成 24 小时
		{"from=" + past.Add(-29*24*time.Hour).Format(time.RFC3339) + "&to=" + past.Add(24*time.Hour+time.Minute).Format(time.RFC3339), "30d", slomodel.WindowExact, false},
		{"from=" + past.Add(-30*24*time.Hour).Format(time.RFC3339) + "&to=" + past.Format(time.RFC3339), slomodel.DefaultWindow, slomodel.WindowCustom, false},
		{"from=" + past.Add(-400*24*time.Hour).Format(time.RFC3339), "", "", true},
		{"from=" + past.Format(time.RFC3339) + "&to=" + past.Add(3*time.Hour).Format(time.RFC3339), slomodel.DefaultWindow, slomodel.WindowCustom, false},
		{"since=xx", "", "", true},
	}
	for _, c := range cases {
		got, note, err := sloWindowParam(httptest.NewRequest("GET", "/x?"+c.query, nil))
		if (err != nil) != c.wantErr || got != c.want || note != c.note {
			t.Errorf("%q → (%q, %q, %v), want (%q, %q, err=%v)", c.query, got, note, err, c.want, c.note, c.wantErr)
		}
	}
}
