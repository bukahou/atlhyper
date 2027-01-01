package history

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
	"AtlHyper/model/history"
	"AtlHyper/model/log"
)

// 主控存着按这些语句算好的小时，语句一改，新旧两种取法就会加在一起。
// 这条测试红了：给 apm.HourStatsScheme（或 log.HourStatsScheme）加一，再把下面的指纹换成新的。
// 机器与网址的给 history.Scheme 加一。
// 只多了一列、不带它的旧小时照样能与新的相加的（RequestStats.Estimated），只换指纹：加一会让存着的小时作废，比数据的保留期更早的补不回来
func TestHourStatsScheme(t *testing.T) {
	print := func(queries ...string) string {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(queries, "\n"))))[:16]
	}
	// 入口的两条（请求数、耗时分布）在 ingress 那边，按整点小时取一次，记下真的发出去的
	sites := querytest.NewSQLCapture(t)
	if _, err := NewHistoryHoursRepository(sites, nil, nil).SiteHours(context.Background(), command.HourRange{From: querytest.TestHour, To: querytest.TestHour.Add(time.Hour)}); err != nil || len(sites.Queries) != 2 {
		t.Fatalf("按小时取入口：%d 条查询，%v", len(sites.Queries), err)
	}
	for _, c := range []struct {
		kind   string
		scheme int
		got    string
		want   map[int]string
	}{
		{"链路", apm.HourStatsScheme, print(hourServicesSQL("W"), hourOperationsSQL("W"), hourEdgesSQL("C", "P"), hourClientsSQL("W")), map[int]string{1: "6078a1e61a20f737"}},
		{"日志", log.HourStatsScheme, print(hourLogLevelsSQL("W")), map[int]string{1: "90a7a1158d2043c1"}},
		{"机器与网址", history.Scheme, print(append([]string{machineBandsSQL("M", false), machineCapacitySQL, machineChipsSQL,
			sites.Queries[0], sites.Queries[1]}, machineMinutes...)...), map[int]string{1: "2d406087e09a93ff"}},
	} {
		if c.want[c.scheme] != c.got {
			t.Errorf("%s第 %d 版的指纹是 %q，语句现在是 %q", c.kind, c.scheme, c.want[c.scheme], c.got)
		}
	}
}
