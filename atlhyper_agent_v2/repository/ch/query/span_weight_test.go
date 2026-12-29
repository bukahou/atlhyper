package query

import (
	"regexp"
	"strings"
	"testing"
)

// 应用只送一部分链路时：每秒次数、给人看的个数都按比例乘回去；错误率照旧用收到的算
func TestQueries_ScaleCountsBySamplingRatio(t *testing.T) {
	conds := []string{"Timestamp >= now() - INTERVAL 900 SECOND"}
	byCount := regexp.MustCompile(`count\(\) / \d+`)
	for name, c := range map[string]struct{ query, column string }{
		"服务":      {listServicesQuery(900, conds[0]), "TraceState"},
		"接口":      {listOperationsQuery(900, conds[0]), "TraceState"},
		"依赖图的服务":  {topologyNodesQuery(900, conds[0]), "TraceState"},
		"依赖图的调用":  {topologyEdgesQuery(conds[0]), "t2.TraceState"},
		"依赖图的对端":  {topologyClientQuery(conds, false), "TraceState"},
		"各服务的曲线":  {servicesSeriesQuery(60, conds), "TraceState"},
		"状态码":     {httpStatsQuery(conds[0]), "TraceState"},
		"数据库操作":   {dbStatsQuery(conds[0]), "TraceState"},
		"请求从哪来":   {breakdownValuesQuery(conds[0]), "TraceState"},
		"按小时的服务":  {hourServicesSQL(conds[0]), "TraceState"},
		"按小时的接口":  {hourOperationsSQL(conds[0]), "TraceState"},
		"按小时的调用":  {hourEdgesSQL(conds[0], conds[0]), "TraceState"},
		"按小时的调用方": {hourClientsSQL(conds[0]), "TraceState"},
	} {
		if !strings.Contains(c.query, spanWeightExpr(strings.TrimSuffix(strings.TrimSuffix(c.column, "TraceState"), "."))) {
			t.Errorf("%s：没有按采样的比例乘回去：\n%s", name, c.query)
		}
		if byCount.MatchString(c.query) {
			t.Errorf("%s：每秒次数用的是收到的个数：\n%s", name, c.query)
		}
	}
	// 子查询先把要用的列挑出来，少带了外面就没有
	if inner, _, _ := strings.Cut(hourEdgesSQL("C", "P"), "AS child"); !strings.Contains(inner[strings.LastIndex(inner, "SELECT"):], "TraceState") {
		t.Error("按小时的调用：被调方那一侧没有带出 TraceState")
	}
}
