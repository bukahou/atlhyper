package trace

import (
	"strconv"
	"strings"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// operation.go — 链路段属性的新旧名字、操作名、对端在 ClickHouse 里的写法。
//
// 规则与属性名只在 model/apm/semconv.go 定义一次（链路详情在 Go 里按它算）；这里把同一条规则写成 SQL，
// 给要在库里聚合的查询用（接口统计、错误分组、链路列表的根请求与筛选、相关性分析）。
// ⛔ 查询里不另写这些属性名的字面量，也不按原始段名（SpanName）分组或筛选操作。

// queryStringPattern 查询串（apm.URLQuerySep 起到末尾）。用十六进制写 ?：clickhouse-go 带参数绑定时把
// 查询文本里每一个 ?（包括字符串字面量里的）都当成占位符，生成的 SQL 里 ⛔ 不能出现字面的 ?
const queryStringPattern = `\x3F.*`

// targetPathExpr 请求的路径（不带查询串）：url.path（旧 http.target），没有时从 url.full 里取（apm.TargetPathOf）
func targetPathExpr() string {
	p := sqlpart.SpanAttrExpr(apm.AttrURLPath)
	return "if(" + p + " != '', replaceRegexpOne(" + p + ", " + sqlpart.SQLString(queryStringPattern) + ", ''), path(" + sqlpart.SpanAttrExpr(apm.AttrURLFull) + "))"
}

// foldPathExpr 按段折叠纯数字与 UUID（apm.FoldPath）
func foldPathExpr(x string) string {
	matches := make([]string, len(apm.FoldSegmentPatterns))
	for i, p := range apm.FoldSegmentPatterns {
		matches[i] = "match(seg, " + sqlpart.SQLString(p) + ")"
	}
	sep := sqlpart.SQLString(apm.FoldPathSep)
	folded := "arrayStringConcat(arrayMap(seg -> if(" + strings.Join(matches, " OR ") + ", " + sqlpart.SQLString(apm.FoldPlaceholder) + ", seg), splitByChar(" + sep + ", " + x + ")), " + sep + ")"
	return "if(position(" + x + ", " + sep + ") > 0, " + folded + ", " + x + ")"
}

// OperationExpr 一段的操作名（apm.OperationOf）
func OperationExpr() string {
	method := sqlpart.SpanAttrExpr(apm.AttrHTTPMethod)
	route := "if(" + sqlpart.SpanAttrExpr(apm.AttrHTTPRoute) + " != '', " + sqlpart.SpanAttrExpr(apm.AttrHTTPRoute) + ", " + sqlpart.SpanAttrExpr(apm.AttrURLTemplate) + ")"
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
	svc, method := sqlpart.SpanAttrExpr(apm.AttrRPCService), sqlpart.SpanAttrExpr(apm.AttrRPCMethod)
	return "multiIf(" + svc + " != '', concat(" + svc + ", " + sqlpart.SQLString(apm.FoldPathSep) + ", " + method + "), " +
		sqlpart.SpanAttrExpr(apm.AttrRPCSystem) + " != '', " + method + ", '')"
}

// rpcStatusNameExpr 远程调用的状态名（大写）：现行约定 rpc.status_code 写名字，Connect 旧约定写小写的名字；
// 旧约定 gRPC 的数字另按 apm.ClientGRPCStatusCodes 比（errorClassExpr）
func rpcStatusNameExpr() string {
	named, connect := sqlpart.SpanAttrExpr(apm.AttrRPCStatus), sqlpart.SpanAttrExpr(apm.AttrConnectRPCErrorCode)
	return "upper(if(" + named + " != '', " + named + ", " + connect + "))"
}

// peerExpr 调用一侧的段调的是谁（apm.PeerOf）；不是调用一侧的段为空串
func peerExpr() string {
	svc, addr := sqlpart.SpanAttrExpr(apm.AttrPeerService), sqlpart.SpanAttrExpr(apm.AttrServerAddress)
	return "if(SpanKind = " + apm.SQLSpanKindClient + ", multiIf(" +
		svc + " != '', " + svc + ", " + addr + " != '', " + addr + ", " + sqlpart.SpanAttrExpr(apm.AttrDBSystem) + "), '')"
}

// peerServiceExpr 调用一侧：埋点写明的被调服务名（peer.service）
func peerServiceExpr() string { return sqlpart.SpanAttrExpr(apm.AttrPeerService) }

// PeerHostExpr 调用一侧：被调方的主机。server.address（旧 net.peer.name），没有时取 url.full（旧 http.url）里的主机
func PeerHostExpr() string {
	addr := sqlpart.SpanAttrExpr(apm.AttrServerAddress)
	return "if(" + addr + " != '', " + addr + ", domain(" + sqlpart.SpanAttrExpr(apm.AttrURLFull) + "))"
}

// PeerPortExpr 调用一侧：被调方的端口（与 PeerHostExpr 取自同一处）；没写时为空串
func PeerPortExpr() string {
	full := sqlpart.SpanAttrExpr(apm.AttrURLFull)
	return "if(" + sqlpart.SpanAttrExpr(apm.AttrServerAddress) + " != '', " + sqlpart.SpanAttrExpr(apm.AttrServerPort) +
		", if(port(" + full + ") > 0, toString(port(" + full + ")), ''))"
}

// httpStatusExpr HTTP 状态码（字符串；没有为空串）
func httpStatusExpr() string { return sqlpart.SpanAttrExpr(apm.AttrHTTPStatus) }

// errorClassExpr 出错的一段属于哪一类：apm.ErrorClassClient（调用方的问题：4xx、gRPC 里调用方的那几种状态（数字与名字两种写法）、
// AI 调工具时被退回给模型的）或空串（服务端的）。只看状态码与 error.type 这些枚举值，⛔ 不看错误文字
func errorClassExpr() string {
	codes := make([]string, len(apm.ClientGRPCStatusCodes))
	for i, c := range apm.ClientGRPCStatusCodes {
		codes[i] = strconv.Itoa(c)
	}
	returned := make([]string, len(apm.ToolReturnedErrorTypes))
	for i, t := range apm.ToolReturnedErrorTypes {
		returned[i] = sqlpart.SQLString(t)
	}
	names := make([]string, 0, len(apm.ClientGRPCStatusCodes))
	for _, n := range apm.ClientGRPCStatusNameList() {
		names = append(names, sqlpart.SQLString(n))
	}
	return "if(toInt32OrZero(" + httpStatusExpr() + ") BETWEEN 400 AND 499" +
		" OR toInt32OrZero(" + sqlpart.SpanAttrExpr(apm.AttrGRPCStatus) + ") IN (" + strings.Join(codes, ", ") + ")" +
		" OR " + rpcStatusNameExpr() + " IN (" + strings.Join(names, ", ") + ")" +
		" OR (" + sqlpart.SpanAttr(apm.GenAIAttrOperationName) + " = " + sqlpart.SQLString(apm.GenAIOpExecuteTool) +
		" AND " + sqlpart.SpanAttr(apm.AttrErrorType) + " IN (" + strings.Join(returned, ", ") + "))" +
		", " + sqlpart.SQLString(apm.ErrorClassClient) + ", '')"
}

// ServerFailureCond 一段算「失败」：标了出错且不是调用方的问题。服务的错误率、成功率按它数（与 SLO 不算 4xx 一致）
func ServerFailureCond() string {
	return "StatusCode = " + apm.SQLStatusCodeError + " AND " + errorClassExpr() + " = ''"
}

// hasKey 属性里有没有这个键。与「取值不为空」一起写：单写后者时 ClickHouse 要读出每一行的整份属性才知道有没有，
// 先问键的话按跳数索引（mapKeys 的 bloom_filter）整块跳过没有这个键的数据
func hasKey(column, key string) string {
	return "mapContains(" + column + ", " + sqlpart.SQLString(key) + ")"
}
