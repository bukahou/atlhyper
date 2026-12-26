// Package selfresource AtlHyper 自己（主控、Agent）报 OpenTelemetry 时的资源属性：标准变量
// （OTEL_RESOURCE_ATTRIBUTES、OTEL_SERVICE_NAME）没给的几项从现有配置推出，推不出的不报，并说明缺了什么。
//
// 推出来的只是默认值：标准变量给了的一律以标准变量为准（调用方把这里的属性放在 resource.WithFromEnv 之前）。
package selfresource

import (
	"os"
	"strings"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"

	"AtlHyper/common/buildinfo"
)

// ProductNamespace AtlHyper 自己的命名空间名：部署在「<它>-<环境>」命名空间里时，环境取后缀
const ProductNamespace = "atlhyper"

// serviceAccountNamespaceFile 集群里每个 Pod 都挂着的、自己所在命名空间的文件（没配 POD_NAMESPACE 时读它）
const serviceAccountNamespaceFile = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"

// Inputs 推资源属性用到的现有配置
type Inputs struct {
	// K8sNamespace / PodName 所在的命名空间与 Pod（Downward API；没有时为空）
	K8sNamespace string
	PodName      string
	// Version 构建时写进二进制的版本（buildinfo.Version）；空或 buildinfo.Unknown 时不报
	Version string
}

// Identity 推出来的身份（启动日志写明来源用）
type Identity struct {
	ServiceNamespace string // 空 = 不报
	Environment      string // 空 = 推不出，不报
	Version          string // 空 = 不知道，不报
	InstanceID       string
	K8sNamespace     string
	PodName          string
}

// EnvironmentFromNamespace 命名空间是「atlhyper-<环境>」时取出环境；就叫 atlhyper 或别的名字时推不出（空串）
func EnvironmentFromNamespace(k8sNamespace string) string {
	env, ok := strings.CutPrefix(k8sNamespace, ProductNamespace+"-")
	if !ok {
		return ""
	}
	return env
}

// Resolve 按现有配置推身份：服务的命名空间 = 所在的 K8s 命名空间（与以前报的相同，实体键只多出环境）；
// 环境按命名空间后缀推；版本取调用方给的（构建时写进二进制的）；实例 = Pod 名，没有时取主机名，再没有时生成一个
func Resolve(in Inputs) Identity {
	id := Identity{K8sNamespace: in.K8sNamespace, PodName: in.PodName}
	id.ServiceNamespace = in.K8sNamespace
	id.Environment = EnvironmentFromNamespace(in.K8sNamespace)
	if in.Version != buildinfo.Unknown {
		id.Version = in.Version
	}
	id.InstanceID = in.PodName
	if id.InstanceID == "" {
		if h, err := os.Hostname(); err == nil {
			id.InstanceID = h
		}
	}
	if id.InstanceID == "" {
		id.InstanceID = uuid.NewString()
	}
	return id
}

// Attributes 推出来的资源属性（不含 service.name：各组件自己定）；空的不报
func (id Identity) Attributes() []attribute.KeyValue {
	var attrs []attribute.KeyValue
	if id.ServiceNamespace != "" {
		attrs = append(attrs, semconv.ServiceNamespace(id.ServiceNamespace))
	}
	if id.Environment != "" {
		attrs = append(attrs, semconv.DeploymentEnvironmentNameKey.String(id.Environment))
	}
	if id.Version != "" {
		attrs = append(attrs, semconv.ServiceVersion(id.Version))
	}
	attrs = append(attrs, semconv.ServiceInstanceID(id.InstanceID))
	if id.K8sNamespace != "" {
		attrs = append(attrs, semconv.K8SNamespaceName(id.K8sNamespace))
	}
	if id.PodName != "" {
		attrs = append(attrs, semconv.K8SPodName(id.PodName))
	}
	return attrs
}

// Missing 最终的资源属性里还缺的标准项（启动日志写明怎么补）：环境、服务的命名空间、版本
func Missing(final []attribute.KeyValue) []string {
	have := map[attribute.Key]bool{}
	for _, kv := range final {
		if kv.Value.Emit() != "" {
			have[kv.Key] = true
		}
	}
	var out []string
	for _, k := range []attribute.Key{semconv.DeploymentEnvironmentNameKey, semconv.ServiceNamespaceKey, semconv.ServiceVersionKey} {
		if !have[k] {
			out = append(out, string(k))
		}
	}
	return out
}

// K8sNamespaceOr 给了就用给的，否则读 Pod 里挂着的自己所在的命名空间（不在集群里时为空）
func K8sNamespaceOr(configured string) string {
	if configured != "" {
		return configured
	}
	b, err := os.ReadFile(serviceAccountNamespaceFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// K8sPodNameOr 给了就用给的；没给、又在集群里时取容器的主机名（K8s 把它设成 Pod 名）；不在集群里时为空
func K8sPodNameOr(configured string) string {
	return podNameOr(configured, serviceAccountNamespaceFile)
}

func podNameOr(configured, namespaceFile string) string {
	if configured != "" {
		return configured
	}
	if _, err := os.Stat(namespaceFile); err != nil {
		return ""
	}
	host, err := os.Hostname()
	if err != nil {
		return ""
	}
	return host
}
