package command

import "testing"

func TestQueryProbesParams_Validate(t *testing.T) {
	cases := []struct {
		name string
		p    QueryProbesParams
		ok   bool
	}{
		{"默认 latest", QueryProbesParams{}, true},
		{"latest 次数", QueryProbesParams{Attempts: 5, TimeWindow: TimeWindow{Since: "15m"}}, true},
		{"次数越界", QueryProbesParams{Attempts: MaxProbeAttempts + 1}, false},
		{"bars", QueryProbesParams{SubAction: ProbesBars, BucketSeconds: 1800, TimeWindow: TimeWindow{Since: "24h"}}, true},
		{"bars 缺格宽", QueryProbesParams{SubAction: ProbesBars, TimeWindow: TimeWindow{Since: "24h"}}, false},
		{"格太多", QueryProbesParams{SubAction: ProbesBars, BucketSeconds: 60, TimeWindow: TimeWindow{Since: "24h"}}, false},
		{"series 缺 host", QueryProbesParams{SubAction: ProbesSeries, BucketSeconds: 300}, false},
		{"series", QueryProbesParams{SubAction: ProbesSeries, Host: "shop.example.com", BucketSeconds: 300, TimeWindow: TimeWindow{Since: "6h"}}, true},
		{"since 太长", QueryProbesParams{TimeWindow: TimeWindow{Since: "240h"}}, false},
		{"未知子动作", QueryProbesParams{SubAction: "drop"}, false},
		{"最近一次没打开缺 host", QueryProbesParams{SubAction: ProbesLastFailure, TimeWindow: TimeWindow{Since: "1h"}}, false},
		{"最近一次没打开", QueryProbesParams{SubAction: ProbesLastFailure, Host: "shop.example.com", Expect: "2xx", TimeWindow: TimeWindow{Since: "7d"}}, true},
		{"最近一次没打开不给期望（按默认）", QueryProbesParams{SubAction: ProbesLastFailure, Host: "shop.example.com"}, true},
		{"最近一次没打开，4xx 也不算", QueryProbesParams{SubAction: ProbesLastFailure, Host: "shop.example.com", Expect: "2xx_3xx_4xx"}, true},
		{"第一次打开成功", QueryProbesParams{SubAction: ProbesFirstOpened, TimeWindow: TimeWindow{Since: "192h"}}, true},
		{"第一次打开成功，回看太长", QueryProbesParams{SubAction: ProbesFirstOpened, TimeWindow: TimeWindow{Since: "193h"}}, false},
		{"期望不认识", QueryProbesParams{SubAction: ProbesLastFailure, Host: "shop.example.com", Expect: "4xx"}, false},
	}
	for _, c := range cases {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s：%v", c.name, err)
		}
	}
	if !RecordsHistory(ActionQueryProbes, SourceAI) || RecordsHistory(ActionQueryProbes, SourceWeb) {
		t.Error("Web 发起的探测查询不写指令历史")
	}
	if CheckSource(ActionQueryProbes, SourceAI) == nil {
		t.Error("AI 不能发探测查询")
	}
}
