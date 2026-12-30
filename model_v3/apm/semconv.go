package apm

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// semconv.go 链路段属性的新旧两种名字，与由属性得出的「操作名」「对端」。
//
// OpenTelemetry 的语义约定在 1.20 前后给 HTTP、数据库属性改过名（http.method → http.request.method、
// http.status_code → http.response.status_code、db.statement → db.query.text …），应用侧 SDK 升级后
// 发的就是新名字。读这些属性的地方（链路详情的解析、Agent 各聚合查询的 SQL）只经这张表取，
// 新旧两种都认：先认新名字，没有再依次认旧名字。⛔ 不在别处另写这些属性名的字面量。

// SpanAttr 一个属性的现行名字与旧名字
type SpanAttr struct {
	Name   string   // 现行约定
	Legacy []string // 旧约定（按先后认）
}

// Names 先新后旧
func (a SpanAttr) Names() []string {
	return append([]string{a.Name}, a.Legacy...)
}

// From 在一段的属性里取值：先新后旧，第一个非空的
func (a SpanAttr) From(attrs map[string]string) string {
	for _, n := range a.Names() {
		if v := attrs[n]; v != "" {
			return v
		}
	}
	return ""
}

// 链路段属性（span attributes）
var (
	AttrHTTPMethod = SpanAttr{Name: "http.request.method", Legacy: []string{"http.method"}}
	AttrHTTPStatus = SpanAttr{Name: "http.response.status_code", Legacy: []string{"http.status_code"}}
	// AttrHTTPRoute 收请求一侧的路由模板（如 /users/{id}）
	AttrHTTPRoute = SpanAttr{Name: "http.route"}
	// AttrURLTemplate 调用一侧的地址模板（新约定才有）
	AttrURLTemplate = SpanAttr{Name: "url.template"}
	AttrURLFull     = SpanAttr{Name: "url.full", Legacy: []string{"http.url"}}
	// AttrURLPath 收请求一侧的路径；旧约定的 http.target 带查询串，取用时去掉（URLQuerySep 之后的部分）
	AttrURLPath = SpanAttr{Name: "url.path", Legacy: []string{"http.target"}}
	// AttrServerAddress / AttrServerPort 调用一侧：被调方的主机与端口（旧约定 net.peer.*）
	AttrServerAddress = SpanAttr{Name: "server.address", Legacy: []string{"net.peer.name"}}
	AttrServerPort    = SpanAttr{Name: "server.port", Legacy: []string{"net.peer.port"}}
	// AttrPeerService 调用一侧：埋点里写明的被调服务名
	AttrPeerService = SpanAttr{Name: "peer.service"}
	// AttrClientAddress / AttrUserAgent 收请求一侧：调用方的地址与 User-Agent 原文（相关性分析的维度）
	AttrClientAddress = SpanAttr{Name: "client.address"}
	AttrUserAgent     = SpanAttr{Name: "user_agent.original"}

	AttrDBSystem     = SpanAttr{Name: "db.system.name", Legacy: []string{"db.system"}}
	AttrDBNamespace  = SpanAttr{Name: "db.namespace", Legacy: []string{"db.name"}}
	AttrDBOperation  = SpanAttr{Name: "db.operation.name", Legacy: []string{"db.operation"}}
	AttrDBCollection = SpanAttr{Name: "db.collection.name", Legacy: []string{"db.sql.table"}}
	AttrDBQueryText  = SpanAttr{Name: "db.query.text", Legacy: []string{"db.statement"}}

	// AttrRPCSystem 远程调用的系统（grpc、connect_rpc …）：现行约定改名为 rpc.system.name
	AttrRPCSystem = SpanAttr{Name: "rpc.system.name", Legacy: []string{"rpc.system"}}
	// AttrRPCService 旧约定的服务名（现行约定已弃用，服务名并进了 rpc.method 的全名）
	AttrRPCService = SpanAttr{Name: "rpc.service"}
	// AttrRPCMethod 方法：旧约定只有方法名（与 rpc.service 拼），现行约定是全名「服务/方法」
	AttrRPCMethod = SpanAttr{Name: "rpc.method"}
	// AttrRPCStatus 现行约定的状态码（字符串，状态的名字，如 UNAVAILABLE）
	AttrRPCStatus = SpanAttr{Name: "rpc.status_code"}
	// AttrGRPCStatus 旧约定的 gRPC 状态码（数字）；与名字的对应见 GRPCStatusNames
	AttrGRPCStatus = SpanAttr{Name: "rpc.grpc.status_code"}
	// AttrConnectRPCErrorCode 旧约定里 Connect 协议的错误码（字符串，小写的状态名，如 not_found）
	AttrConnectRPCErrorCode = SpanAttr{Name: "rpc.connect_rpc.error_code"}

	// AttrCodeFilePath / AttrCodeLineNumber 记下这条日志（或这一段）的源码位置：现行约定 code.file.path、code.line.number，
	// 旧约定 code.filepath、code.lineno。没有调用栈时，错误详情按它给出错的位置
	AttrCodeFilePath   = SpanAttr{Name: "code.file.path", Legacy: []string{"code.filepath"}}
	AttrCodeLineNumber = SpanAttr{Name: "code.line.number", Legacy: []string{"code.lineno"}}
	// AttrCodeFunctionName 函数的全限定名（现行约定 code.function.name）；旧约定 code.function 只有函数名、类或模块另在
	// CodeNamespaceLegacy 里，取用时拼成「命名空间.函数」
	AttrCodeFunctionName = SpanAttr{Name: "code.function.name", Legacy: []string{"code.function"}}
)

// URLQuerySep 路径与查询串的分隔符（旧约定 http.target 里带查询串）
const URLQuerySep = "?"

// TargetPathOf 请求的路径（不带查询串）：收请求一侧取 url.path（旧 http.target），调用一侧从 url.full 里取
func TargetPathOf(attrs map[string]string) string {
	if p := AttrURLPath.From(attrs); p != "" {
		p, _, _ = strings.Cut(p, URLQuerySep)
		return p
	}
	if full := AttrURLFull.From(attrs); full != "" {
		if u, err := url.Parse(full); err == nil {
			return u.EscapedPath() // 原样（不解码），与 ClickHouse 的 path() 一致
		}
	}
	return ""
}

// HTTPOf 段上的 HTTP 属性；不是 HTTP 的段（方法、状态码、地址都没有）为 nil。
// 被调方的主机与端口只在调用一侧的段上取
func HTTPOf(kind string, attrs map[string]string) *SpanHTTP {
	method, status, full := AttrHTTPMethod.From(attrs), AttrHTTPStatus.From(attrs), AttrURLFull.From(attrs)
	if method == "" && status == "" && full == "" {
		return nil
	}
	h := &SpanHTTP{Method: method, Route: firstNonEmpty(AttrHTTPRoute.From(attrs), AttrURLTemplate.From(attrs)), URL: full, Path: TargetPathOf(attrs)}
	h.StatusCode, _ = strconv.Atoi(status)
	if kind == SpanKindClient {
		h.Server = AttrServerAddress.From(attrs)
		h.ServerPort, _ = strconv.Atoi(AttrServerPort.From(attrs))
	}
	return h
}

// DBOf 段上的数据库属性；不是数据库调用的段为 nil
func DBOf(attrs map[string]string) *SpanDB {
	sys := AttrDBSystem.From(attrs)
	if sys == "" {
		return nil
	}
	return &SpanDB{
		System:    sys,
		Name:      AttrDBNamespace.From(attrs),
		Operation: AttrDBOperation.From(attrs),
		Table:     AttrDBCollection.From(attrs),
		Statement: AttrDBQueryText.From(attrs),
	}
}

// RPCOf 段上的远程调用属性；不是远程调用的段为 nil。
// 旧约定：rpc.service + rpc.method（方法名）；现行约定：没有 rpc.service，rpc.method 是全名「服务/方法」，拆开后与旧约定同形
func RPCOf(attrs map[string]string) *SpanRPC {
	sys, svc, method := AttrRPCSystem.From(attrs), AttrRPCService.From(attrs), AttrRPCMethod.From(attrs)
	if svc != "" {
		return &SpanRPC{System: sys, Service: svc, Method: method}
	}
	if sys == "" || method == "" {
		return nil
	}
	if i := strings.LastIndex(method, FoldPathSep); i > 0 && i < len(method)-1 {
		return &SpanRPC{System: sys, Service: method[:i], Method: method[i+1:]}
	}
	return &SpanRPC{System: sys, Method: method}
}

// RPCFullMethod 远程调用的操作名「服务/方法」：旧约定把 rpc.service 与 rpc.method 拼起来；
// 现行约定（有 rpc.system.name 或 rpc.system、没有 rpc.service）rpc.method 本身就是全名。不是远程调用为空串
func RPCFullMethod(attrs map[string]string) string {
	if svc := AttrRPCService.From(attrs); svc != "" {
		return svc + FoldPathSep + AttrRPCMethod.From(attrs)
	}
	if AttrRPCSystem.From(attrs) != "" {
		return AttrRPCMethod.From(attrs)
	}
	return ""
}

// PeerOf 调用一侧的段调的是谁：埋点写明的服务名，没有时取被调方主机，再没有时取数据库种类；
// 不是调用一侧的段为空串。（Agent 的聚合查询里同一条规则的 SQL 写法见 query/operation.go）
func PeerOf(kind string, attrs map[string]string) string {
	if kind != SpanKindClient {
		return ""
	}
	return firstNonEmpty(AttrPeerService.From(attrs), AttrServerAddress.From(attrs), AttrDBSystem.From(attrs))
}

// ============================================================
// 操作名：接口统计、错误分组、链路列表共用的一条规则
// ============================================================
//
//  1. 段上有路由模板（http.route；调用一侧 url.template）：方法 + 模板
//  2. 调用一侧的段：远程调用为「服务/方法」（RPCFullMethod，新旧约定都认）；HTTP 为「方法 + 被调的路径」（段名常常只是 HTTP POST）
//  3. 其余用段名
//
// 2、3 的路径里纯数字的段、UUID 形状的段折成 FoldPlaceholder，别的不动（没有路由模板的服务兜底：
// 同一个接口不同编号不各算一种）。Agent 的聚合查询在 ClickHouse 里按同一条规则算（query/operation.go），
// 两处用的是这里的同一组常量；改规则时两处一起改。

// FoldPlaceholder 折叠后的占位
const FoldPlaceholder = "{id}"

// FoldSegmentPatterns 整段匹配就折叠的写法（RE2，Go 与 ClickHouse 同一种正则）：纯数字、UUID
var FoldSegmentPatterns = []string{
	`^[0-9]+$`,
	`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`,
}

// FoldPathSep 按它切段
const FoldPathSep = "/"

var foldSegmentRes = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(FoldSegmentPatterns))
	for i, p := range FoldSegmentPatterns {
		out[i] = regexp.MustCompile(p)
	}
	return out
}()

// FoldPath 按 FoldPathSep 切段，整段是纯数字或 UUID 的换成 FoldPlaceholder
func FoldPath(s string) string {
	if !strings.Contains(s, FoldPathSep) {
		return s
	}
	segs := strings.Split(s, FoldPathSep)
	for i, seg := range segs {
		for _, re := range foldSegmentRes {
			if re.MatchString(seg) {
				segs[i] = FoldPlaceholder
				break
			}
		}
	}
	return strings.Join(segs, FoldPathSep)
}

// OperationOf 一段的操作名（规则见上）
func OperationOf(kind, spanName string, attrs map[string]string) string {
	method := AttrHTTPMethod.From(attrs)
	if route := firstNonEmpty(AttrHTTPRoute.From(attrs), AttrURLTemplate.From(attrs)); route != "" {
		return joinNonEmpty(method, route)
	}
	if kind == SpanKindClient {
		if m := RPCFullMethod(attrs); m != "" {
			return m
		}
		if p := TargetPathOf(attrs); method != "" && p != "" {
			return method + " " + FoldPath(p)
		}
	}
	return FoldPath(spanName)
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

// joinNonEmpty 方法与路由之间空一格；没有方法时只有路由
func joinNonEmpty(method, route string) string {
	if method == "" {
		return route
	}
	return method + " " + route
}

// SpanPeerOf 调用一侧的段调的是谁（埋点写明的服务名、被调方的主机与端口）；不是调用一侧、或两样都没写时为 nil。
// 被调服务以链路里它下一段的服务为准，见 AttachPeerServices
func SpanPeerOf(kind string, attrs map[string]string) *SpanPeer {
	if kind != SpanKindClient {
		return nil
	}
	p := &SpanPeer{Service: AttrPeerService.From(attrs), Address: AttrServerAddress.From(attrs)}
	if port := AttrServerPort.From(attrs); p.Address != "" && port != "" {
		p.Address = net.JoinHostPort(p.Address, port)
	}
	if *p == (SpanPeer{}) {
		return nil
	}
	return p
}

// AttachPeerServices 调用一侧的段：被调服务取这条链路里它下一段所属的服务（与自己不同的那个）；
// 下一段不在链路里时保留埋点写明的
func AttachPeerServices(spans []Span) {
	byParent := make(map[string][]int, len(spans))
	for i := range spans {
		byParent[spans[i].ParentSpanId] = append(byParent[spans[i].ParentSpanId], i)
	}
	for i := range spans {
		s := &spans[i]
		if s.SpanKind != SpanKindClient {
			continue
		}
		for _, k := range byParent[s.SpanId] {
			if c := spans[k]; c.SpanId != s.SpanId && c.ServiceName != "" && !sameService(s, &c) {
				if s.Peer == nil {
					s.Peer = &SpanPeer{}
				}
				s.Peer.Service = c.ServiceName
				break
			}
		}
	}
}

// sameService 两段是不是同一个服务的。只比名字的话，另一个命名空间里、或外面的机器上同名的那个会当成自己
func sameService(a, b *Span) bool {
	return a.ServiceName == b.ServiceName && a.Resource.NamespaceName == b.Resource.NamespaceName && (a.Resource.MachineName == "") == (b.Resource.MachineName == "")
}

// OperationName 这一段给人看的名字：操作名（OperationOf）；旧版 Agent 没给时退回段名
func (s *Span) OperationName() string {
	if s.Operation != "" {
		return s.Operation
	}
	return s.SpanName
}

// CodeNamespaceLegacy 旧约定的 code.namespace（类或模块名）：现行约定已并进 code.function.name（弃用名单里也有它）
const CodeNamespaceLegacy = "code.namespace"
