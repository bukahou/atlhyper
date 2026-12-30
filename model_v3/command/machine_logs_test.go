package command

import (
	"strings"
	"testing"
)

func TestQueryMachineLogsParams_Validate(t *testing.T) {
	hour := TimeWindow{Since: "1h"}
	for name, tc := range map[string]struct {
		params QueryMachineLogsParams
		ok     bool
	}{
		"一台机器最近一小时": {QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Overview: true}, true},
		"一个容器的错误":   {QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Source: "container", Origin: "shop-web", Level: "error", Query: "refused"}, true},
		"没有写哪台":     {QueryMachineLogsParams{TimeWindow: hour}, false},
		"名字不像样":     {QueryMachineLogsParams{Machine: "a' OR 1=1", TimeWindow: hour}, false},
		"没有这种来源":    {QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Source: "secret"}, false},
		"没有这种级别":    {QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Level: "loud"}, false},
		"只写了哪一个":    {QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Origin: "shop-web"}, false},
		"来源太长":      {QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Source: "file", Origin: strings.Repeat("a", maxLogOrigin+1)}, false},
		"一次要太多":     {QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Limit: MaxLogLimit + 1}, false},
		"翻得太深":      {QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Limit: 50, Offset: MaxLogRows}, false},
		"往前翻负的":     {QueryMachineLogsParams{Machine: "backup-01", TimeWindow: hour, Offset: -1}, false},
		"时间段反了":     {QueryMachineLogsParams{Machine: "backup-01", TimeWindow: TimeWindow{StartTime: "2026-01-02T00:00:00Z", EndTime: "2026-01-01T00:00:00Z"}}, false},
	} {
		if err := tc.params.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s：%v", name, err)
		}
	}
}
