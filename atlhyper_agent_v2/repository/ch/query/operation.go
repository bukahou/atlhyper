package query

import (
	"strconv"
	"strings"

	"AtlHyper/model_v3/apm"
)

// operation.go — 链路段属性的新旧名字、操作名、对端在 ClickHouse 里的写法。
//
// 规则与属性名只在 model_v3/apm/semconv.go 定义一次（链路详情在 Go 里按它算）；这里把同一条规则写成 SQL，
// 给要在库里聚合的查询用（接口统计、错误分组、链路列表的根请求与筛选、相关性分析）。
// ⛔ 查询里不另写这些属性名的字面量，也不按原始段名（SpanName）分组或筛选操作。

// sqlString ClickHouse 字符串字面量（转义反斜杠与单引号）
func sqlString(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

// spanAttrExpr 一个属性的取值：先新后旧，第一个非空的（apm.SpanAttr.From 的 SQL 写法）
func spanAttrExpr(a apm.SpanAttr) string {
	return mapAttrExpr("SpanAttributes", a)
}

// logAttrExpr 日志属性（LogAttributes）里的一个属性：与 spanAttrExpr 同样先新后旧
func logAttrExpr(a apm.SpanAttr) string {
	return mapAttrExpr("LogAttributes", a)
}

func mapAttrExpr(column string, a apm.SpanAttr) string {
	names := a.Names()
	col := func(n string) string { return column + "[" + sqlString(n) + "]" }
	expr := col(names[len(names)-1])
	for i := len(names) - 2; i >= 0; i-- {
		expr = "if(" + col(names[i]) + " != '', " + col(names[i]) + ", " + expr + ")"
	}
	return expr
}

// queryStringPattern 查询串（apm.URLQuerySep 起到末尾）。用十六进制写 ?：clickhouse-go 带参数绑定时把
// 查询文本里每一个 ?（包括字符串字面量里的）都当成占位符，生成的 SQL 里 ⛔ 不能出现字面的 ?
const queryStringPattern = `\x3F.*`

// targetPathExpr 请求的路径（不带查询串）：url.path（旧 http.target），没有时从 url.full 里取（apm.TargetPathOf）
func targetPathExpr() string {
	p := spanAttrExpr(apm.AttrURLPath)
	return "if(" + p + " != '', replaceRegexpOne(" + p + ", " + sqlString(queryStringPattern) + ", ''), path(" + spanAttrExpr(apm.AttrURLFull) + "))"
}

// foldPathExpr 按段折叠纯数字与 UUID（apm.FoldPath）
func foldPathExpr(x string) string {
	matches := make([]string, len(apm.FoldSegmentPatterns))
	for i, p := range apm.FoldSegmentPatterns {
		matches[i] = "match(seg, " + sqlString(p) + ")"
	}
	sep := sqlString(apm.FoldPathSep)
	folded := "arrayStringConcat(arrayMap(seg -> if(" + strings.Join(matches, " OR ") + ", " + sqlString(apm.FoldPlaceholder) + ", seg), splitByChar(" + sep + ", " + x + ")), " + sep + ")"
	return "if(position(" + x + ", " + sep + ") > 0, " + folded + ", " + x + ")"
}

// operationExpr 一段的操作名（apm.OperationOf）
func operationExpr() string {
	method := spanAttrExpr(apm.AttrHTTPMethod)
	route := "if(" + spanAttrExpr(apm.AttrHTTPRoute) + " != '', " + spanAttrExpr(apm.AttrHTTPRoute) + ", " + spanAttrExpr(apm.AttrURLTemplate) + ")"
	path := targetPathExpr()
	client := "SpanKind = " + apm.SQLSpanKindClient
	return "multiIf(" +
		route + " != '', if(" + method + " != '', concat(" + method + ", ' ', " + route + "), " + route + "), " +
		client + " AND " + rpcFullMethodExpr() + " != '', " + rpcFullMethodExpr() + ", " +
		client + " AND " + method + " != '' AND " + path + " != '', concat(" + method + ", ' ', " + foldPathExpr(path) + "), " +
		foldPathExpr("SpanName") + ")"
}

// rpcFullMethodExpr 远程调用的「服务/方法」（apm.RPCFullMethod）：旧约定拼 rpc.service 与 rpc.method；
// 现行约定（有 rpc.system.name 或 rpc.system、没有 rpc.service）rpc.method 就是全名；不是远程调用为空串
func rpcFullMethodExpr() string {
	svc, method := spanAttrExpr(apm.AttrRPCService), spanAttrExpr(apm.AttrRPCMethod)
	return "multiIf(" + svc + " != '', concat(" + svc + ", " + sqlString(apm.FoldPathSep) + ", " + method + "), " +
		spanAttrExpr(apm.AttrRPCSystem) + " != '', " + method + ", '')"
}

// rpcStatusNameExpr 远程调用的状态名（大写）：现行约定 rpc.status_code 写名字，Connect 旧约定写小写的名字；
// 旧约定 gRPC 的数字另按 apm.ClientGRPCStatusCodes 比（errorClassExpr）
func rpcStatusNameExpr() string {
	named, connect := spanAttrExpr(apm.AttrRPCStatus), spanAttrExpr(apm.AttrConnectRPCErrorCode)
	return "upper(if(" + named + " != '', " + named + ", " + connect + "))"
}

// peerExpr 调用一侧的段调的是谁（apm.PeerOf）；不是调用一侧的段为空串
func peerExpr() string {
	svc, addr := spanAttrExpr(apm.AttrPeerService), spanAttrExpr(apm.AttrServerAddress)
	return "if(SpanKind = " + apm.SQLSpanKindClient + ", multiIf(" +
		svc + " != '', " + svc + ", " + addr + " != '', " + addr + ", " + spanAttrExpr(apm.AttrDBSystem) + "), '')"
}

// peerServiceExpr 调用一侧：埋点写明的被调服务名（peer.service）
func peerServiceExpr() string { return spanAttrExpr(apm.AttrPeerService) }

// peerHostExpr 调用一侧：被调方的主机。server.address（旧 net.peer.name），没有时取 url.full（旧 http.url）里的主机
func peerHostExpr() string {
	addr := spanAttrExpr(apm.AttrServerAddress)
	return "if(" + addr + " != '', " + addr + ", domain(" + spanAttrExpr(apm.AttrURLFull) + "))"
}

// peerPortExpr 调用一侧：被调方的端口（与 peerHostExpr 取自同一处）；没写时为空串
func peerPortExpr() string {
	full := spanAttrExpr(apm.AttrURLFull)
	return "if(" + spanAttrExpr(apm.AttrServerAddress) + " != '', " + spanAttrExpr(apm.AttrServerPort) +
		", if(port(" + full + ") > 0, toString(port(" + full + ")), ''))"
}

// httpStatusExpr HTTP 状态码（字符串；没有为空串）
func httpStatusExpr() string { return spanAttrExpr(apm.AttrHTTPStatus) }

// errorClassExpr 出错的一段属于哪一类：apm.ErrorClassClient（调用方的问题：4xx、gRPC 里调用方的那几种状态（数字与名字两种写法）、
// AI 调工具时被退回给模型的）或空串（服务端的）。只看状态码与 error.type 这些枚举值，⛔ 不看错误文字
func errorClassExpr() string {
	codes := make([]string, len(apm.ClientGRPCStatusCodes))
	for i, c := range apm.ClientGRPCStatusCodes {
		codes[i] = strconv.Itoa(c)
	}
	returned := make([]string, len(apm.ToolReturnedErrorTypes))
	for i, t := range apm.ToolReturnedErrorTypes {
		returned[i] = sqlString(t)
	}
	names := make([]string, 0, len(apm.ClientGRPCStatusCodes))
	for _, n := range apm.ClientGRPCStatusNameList() {
		names = append(names, sqlString(n))
	}
	return "if(toInt32OrZero(" + httpStatusExpr() + ") BETWEEN 400 AND 499" +
		" OR toInt32OrZero(" + spanAttrExpr(apm.AttrGRPCStatus) + ") IN (" + strings.Join(codes, ", ") + ")" +
		" OR " + rpcStatusNameExpr() + " IN (" + strings.Join(names, ", ") + ")" +
		" OR (" + spanAttr(apm.GenAIAttrOperationName) + " = " + sqlString(apm.GenAIOpExecuteTool) +
		" AND " + spanAttr(apm.AttrErrorType) + " IN (" + strings.Join(returned, ", ") + "))" +
		", " + sqlString(apm.ErrorClassClient) + ", '')"
}

// serverFailureCond 一段算「失败」：标了出错且不是调用方的问题。服务的错误率、成功率按它数（与 SLO 不算 4xx 一致）
func serverFailureCond() string {
	return "StatusCode = " + apm.SQLStatusCodeError + " AND " + errorClassExpr() + " = ''"
}
