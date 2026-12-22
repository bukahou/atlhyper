package apm

import "strings"

// semconv_registry.go 语义约定里 AtlHyper 不读、但接入体检要认得的名字：
//   - 约定的命名空间（属性名第一个点之前的部分）：不在这里的属性是应用自己起的（不在约定里）
//   - 已改名或弃用、而 AtlHyper 的对照表（semconv.go、resource_semconv.go）里没有的旧名
//
// AtlHyper 读的名字（含它们的旧名）只在对照表里；这里只放对照表之外的。

// SpanAttrs 对照表里的全部段属性（接入体检按它认新名与旧名）
func SpanAttrs() []SpanAttr {
	return []SpanAttr{
		AttrHTTPMethod, AttrHTTPStatus, AttrHTTPRoute, AttrURLTemplate, AttrURLFull, AttrURLPath,
		AttrServerAddress, AttrServerPort, AttrPeerService, AttrClientAddress, AttrUserAgent,
		AttrDBSystem, AttrDBNamespace, AttrDBOperation, AttrDBCollection, AttrDBQueryText,
		AttrRPCSystem, AttrRPCService, AttrRPCMethod, AttrRPCStatus, AttrGRPCStatus, AttrConnectRPCErrorCode,
		AttrCodeFilePath, AttrCodeLineNumber, AttrCodeFunctionName, AttrMessagingSystem, AttrMessagingDestination,
	}
}

// 消息队列（只在接入体检里认出来，AtlHyper 还不画消息队列的边）
var (
	AttrMessagingSystem      = SpanAttr{Name: "messaging.system"}
	AttrMessagingDestination = SpanAttr{Name: "messaging.destination.name"}
)

// SemconvNamespaces 语义约定登记过的命名空间（opentelemetry.io 的属性登记表的顶层）
var SemconvNamespaces = []string{
	"android", "app", "artifact", "aspnetcore", "aws", "az", "azure", "browser", "cassandra", "cicd", "client",
	"cloud", "cloudevents", "cloudfoundry", "code", "container", "cpu", "cpython", "db", "deployment", "destination",
	"device", "disk", "dns", "dotnet", "elasticsearch", "enduser", "error", "event", "exception", "faas",
	"feature_flag", "file", "gcp", "gen_ai", "geo", "go", "graphql", "hardware", "heroku", "host", "http", "hw",
	"ios", "jvm", "k8s", "kestrel", "linux", "log", "mainframe", "message", "messaging", "net", "network", "nodejs",
	"oci", "openai", "openshift", "opentracing", "os", "otel", "peer", "pool", "process", "profile", "rpc",
	"security_rule", "server", "service", "session", "signalr", "source", "system", "telemetry", "test", "thread",
	"tls", "url", "user", "user_agent", "v8js", "vcs", "webengine", "zos",
}

// DeprecatedAttrNames 已改名或弃用、对照表里没有的旧名（应用还在发时，接入体检列为「收到了但不认识」）
var DeprecatedAttrNames = []string{
	// HTTP（1.20 前后）
	"http.host", "http.scheme", "http.flavor", "http.user_agent", "http.client_ip", "http.server_name",
	"http.request_content_length", "http.response_content_length", "http.resend_count",
	// 网络（net.* → server.* / client.* / network.*）
	"net.host.name", "net.host.port", "net.host.ip", "net.peer.ip", "net.sock.peer.addr", "net.sock.peer.port",
	"net.sock.peer.name", "net.sock.host.addr", "net.sock.host.port", "net.sock.family", "net.transport",
	"net.protocol.name", "net.protocol.version", "net.app.protocol.name", "net.app.protocol.version",
	// 数据库
	"db.user", "db.connection_string", "db.jdbc.driver_classname", "db.mssql.instance_name",
	"db.cassandra.keyspace", "db.redis.database_index", "db.mongodb.collection",
	// 消息队列
	"messaging.destination", "messaging.destination_kind", "messaging.temp_destination", "messaging.protocol",
	"messaging.protocol_version", "messaging.url", "messaging.conversation_id", "messaging.message_id",
	"messaging.message_payload_size_bytes", "messaging.operation",
	// 其他
	"code.namespace", "exception.escaped", "enduser.role", "enduser.scope",
}

// AttrNamespaceOf 属性名的命名空间（第一个点之前）；没有点时为空串
func AttrNamespaceOf(name string) string {
	ns, _, ok := strings.Cut(name, ".")
	if !ok {
		return ""
	}
	return ns
}
