package query

import (
	"regexp"
	"strings"
	"testing"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
)

// 应用只送一部分链路时：每秒次数、给人看的个数都按比例乘回去；错误率照旧用收到的算
func TestQueries_ScaleCountsBySamplingRatio(t *testing.T) {
	conds := []string{"Timestamp >= now() - INTERVAL 900 SECOND"}
	byCount := regexp.MustCompile(`count\(\) / \d+`)
	for name, c := range map[string]struct{ query, alias string }{
		"服务":     {listServicesQuery(900, conds[0]), ""},
		"接口":     {listOperationsQuery(900, conds[0]), ""},
		"依赖图的服务": {topologyNodesQuery(900, conds[0]), ""},
		"依赖图的调用": {topologyEdgesQuery(conds[0]), "t2"},
		"依赖图的对端": {topologyClientQuery(conds, false), ""},
		"各服务的曲线": {servicesSeriesQuery(60, conds), ""},
		"状态码":    {httpStatsQuery(conds[0]), ""},
		"数据库操作":  {dbStatsQuery(conds[0]), ""},
		"请求从哪来":  {breakdownValuesQuery(conds[0]), ""},
	} {
		if !strings.Contains(c.query, sqlpart.EstimatedCount(c.alias)) {
			t.Errorf("%s：没有按采样的比例乘回去：\n%s", name, c.query)
		}
		if byCount.MatchString(c.query) {
			t.Errorf("%s：每秒次数用的是收到的个数：\n%s", name, c.query)
		}
	}
}
