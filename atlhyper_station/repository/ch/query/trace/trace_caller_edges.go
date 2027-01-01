// trace_caller_edges.go 拓扑里只有调用一侧上报的那部分：数据库与没有对应服务端段的对端。

package trace

import (
	"fmt"
	"strings"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// maxCallerEdgeRows 调用一侧的查询最多读多少行（按调用次数从多到少；dev / prod 共用 ClickHouse）
const maxCallerEdgeRows = apm.MaxCallerEdges

// topologyClientQuery 调用一侧的段按（调用方的命名空间、服务名，数据库种类与库名，对端的 peer.service、主机、端口）一次扫描聚合。
// 数据库调用只按数据库分组（对端几列为空），别的调用只按对端分组（数据库两列为空），各组的分位数都是精确的。
// 失败数两种：errAll 是标了出错的（数据库的错误率照旧按它），failures 是不算调用方的问题的（与服务的错误率同一条规则）。
// 按调用次数从多到少，多取一行看是否到了上限
func topologyClientQuery(timeConds []string, byMinute bool) string {
	q, minutes := "quantiles(0.95, 0.99)(Duration)", ""
	if byMinute { // 同样的行只扫一遍，多几个按分钟的合计列
		minutes = ",\n\t\t       " + apm.SQLCallMinutes(ServerFailureCond()) + ",\n\t\t       " + dbAddressesCol()
	}
	return fmt.Sprintf(`
		SELECT `+ClientCallCols()+`,
		       count() AS calls,
		       countIf(StatusCode = `+apm.SQLStatusCodeError+`) AS errAll,
		       countIf(`+ServerFailureCond()+`) AS failures,
		       arrayElement(`+q+`, 1) / 1e6 AS p95Ms,
		       arrayElement(`+q+`, 2) / 1e6 AS p99Ms,
		       max(Duration) / 1e6 AS maxMs,
		       toFloat64(sum(Duration)) AS durNs,
		       `+sqlpart.EstimatedCount("")+` AS estimated%s
		FROM otel_traces
		WHERE SpanKind = `+apm.SQLSpanKindClient+` AND %s
		GROUP BY `+ClientCallKeys+`
		ORDER BY `+sqlpart.OutsideLast("ns")+`, calls DESC
		LIMIT %d
	`, minutes, strings.Join(timeConds, " AND "), maxCallerEdgeRows+1)
}

// dbAddressesCol 这一组数据库调用调到了哪几个地址（库名相同的两个库靠它分开；分组不按它，数据库节点的分位数才不变）
func dbAddressesCol() string {
	host := PeerHostExpr()
	return fmt.Sprintf("arraySort(groupUniqArrayIf(%d)(%s, %s != '' AND %s != '')) AS addresses",
		apm.MaxCallAddresses+1, host, sqlpart.SpanAttrExpr(apm.AttrDBSystem), host)
}

// ClientCallKeys 调用一侧按什么分组（ClientCallCols 的别名，与 apm.ClientCallKey 同序）
const ClientCallKeys = "ServiceName, ns, env, k8sNs, dbSystem, dbName, peerService, peerHost, peerPort"

// ClientCallCols 分组键的九列：数据库调用只按数据库分（对端几列为空），别的调用只按对端分（数据库两列为空）
func ClientCallCols() string {
	return strings.Join([]string{
		"ServiceName", sqlpart.ServiceNamespaceExpr("") + " AS ns", sqlpart.EnvExpr("") + " AS env", sqlpart.K8sNamespaceExpr("") + " AS k8sNs",
		sqlpart.SpanAttrExpr(apm.AttrDBSystem) + " AS dbSystem",
		"if(dbSystem != '', " + sqlpart.SpanAttrExpr(apm.AttrDBNamespace) + ", '') AS dbName",
		"if(dbSystem = '', " + peerServiceExpr() + ", '') AS peerService",
		"if(dbSystem = '', " + PeerHostExpr() + ", '') AS peerHost",
		"if(dbSystem = '', " + PeerPortExpr() + ", '') AS peerPort",
	}, ",\n\t\t       ")
}
