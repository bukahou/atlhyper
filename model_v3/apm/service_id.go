package apm

import (
	"net/url"
	"regexp"
	"strings"
	"time"
)

// 服务身份 =（命名空间，服务名，环境）。环境不参与「是谁」，但信号按环境分开算，所以键里要带上它。
//
// 键里「名字」那一段的写法（主控的实体键、Agent 拓扑节点的 Id 都用它）：
//   - 没有环境、名字里也没有 '@'：就是名字本身，与环境进键之前逐字相同
//   - 其余：名字与环境各自百分号转义（'@'、'/'、'%' 一定转义）后用 '@' 连起来；环境为空时 '@' 后面为空
//
// 拆的时候看有没有 '@'：转义后的名字与环境里不会出现 '@'，所以最后一个 '@' 就是分隔
const serviceEnvSep = "@"

// EncodeServiceName 键里「名字」那一段：名字 + 环境（规则见上）
func EncodeServiceName(name, env string) string {
	if env == "" && !strings.Contains(name, serviceEnvSep) {
		return name
	}
	return escapeServiceSegment(name) + serviceEnvSep + escapeServiceSegment(env)
}

// DecodeServiceName EncodeServiceName 的反向：拆出名字与环境。没有分隔、或转义写错时整段当名字、环境为空
func DecodeServiceName(segment string) (name, env string) {
	i := strings.LastIndex(segment, serviceEnvSep)
	if i < 0 {
		return segment, ""
	}
	n, errName := url.PathUnescape(segment[:i])
	e, errEnv := url.PathUnescape(segment[i+1:])
	if errName != nil || errEnv != nil {
		return segment, ""
	}
	return n, e
}

// escapeServiceSegment 百分号转义：PathEscape 不转义 '@'，这里另行转义，保证分隔符不出现在段里
func escapeServiceSegment(s string) string {
	return strings.ReplaceAll(url.PathEscape(s), serviceEnvSep, "%40")
}

// ServiceNodeID 拓扑里服务节点的 Id：「命名空间/名字段」（名字段见 EncodeServiceName）；
// 没有环境时与以前的「命名空间/服务名」相同
func ServiceNodeID(namespace, name, env string) string {
	return namespace + "/" + EncodeServiceName(name, env)
}

// ParseServiceNodeID ServiceNodeID 的反向：拆出命名空间、服务名、环境。没有 '/' 的（数据库等）ok = false
func ParseServiceNodeID(id string) (namespace, name, env string, ok bool) {
	namespace, seg, ok := strings.Cut(id, "/")
	if !ok {
		return "", "", "", false
	}
	name, env = DecodeServiceName(seg)
	return namespace, name, env, true
}

// KnownServiceEnv 主控记下的一个服务（命名空间，服务名，环境）最近一次见到的时刻与当时的 K8s 命名空间
type KnownServiceEnv struct {
	Namespace    string    `json:"namespace"`
	Name         string    `json:"name"`
	Environment  string    `json:"environment"`
	K8sNamespace string    `json:"k8sNamespace,omitempty"`
	LastSeen     time.Time `json:"lastSeen"`
}

// DatabaseNodeID 拓扑里数据库节点的编号：「系统:库名」，库名为空时也带冒号
func DatabaseNodeID(system, dbName string) string { return system + ":" + dbName }

// DatabaseNodeName 拓扑里数据库节点的显示名：「系统:库名」，库名为空（没报 db.namespace）时只写系统。
// 节点编号另见 DatabaseNodeID
func DatabaseNodeName(system, dbName string) string {
	if dbName == "" {
		return system
	}
	return system + ":" + dbName
}

// randomDBName 程序启动时随机起的库名（嵌入式数据库的内存库常这样）：一个 UUID
var randomDBName = regexp.MustCompile(`(?i)^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)

// RandomDatabase 数据库节点的库名是随机起的时，拆出系统与编号的前 8 位；不是时 ok 为 false
func RandomDatabase(nodeName string) (system, short string, ok bool) {
	system, name, found := strings.Cut(nodeName, ":")
	if !found || !randomDBName.MatchString(name) {
		return "", "", false
	}
	return system, name[:8], true
}
