package history

import (
	"regexp"
	"strings"
	"testing"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
)

// 按小时存的也一样：应用只送一部分链路时，次数按比例乘回去；错误率照旧用收到的算
func TestHourQueries_ScaleCountsBySamplingRatio(t *testing.T) {
	conds := []string{"Timestamp >= now() - INTERVAL 900 SECOND"}
	byCount := regexp.MustCompile(`count\(\) / \d+`)
	for name, query := range map[string]string{
		"按小时的服务":  hourServicesSQL(conds[0]),
		"按小时的接口":  hourOperationsSQL(conds[0]),
		"按小时的调用":  hourEdgesSQL(conds[0], conds[0]),
		"按小时的调用方": hourClientsSQL(conds[0]),
	} {
		if !strings.Contains(query, sqlpart.EstimatedCount("")) {
			t.Errorf("%s：没有按采样的比例乘回去：\n%s", name, query)
		}
		if byCount.MatchString(query) {
			t.Errorf("%s：每秒次数用的是收到的个数：\n%s", name, query)
		}
	}
	// 子查询先把要用的列挑出来，少带了外面就没有
	if inner, _, _ := strings.Cut(hourEdgesSQL("C", "P"), "AS child"); !strings.Contains(inner[strings.LastIndex(inner, "SELECT"):], "TraceState") {
		t.Error("按小时的调用：被调方那一侧没有带出 TraceState")
	}
}
