package tools

import "github.com/google/jsonschema-go/jsonschema"

// maxEnvironmentLen 环境名的上限（与 Agent 指令的 env 上限一致）
const maxEnvironmentLen = 128

// maxNamespaceLen 命名空间名的上限（K8s 的 DNS label）
const maxNamespaceLen = 63

// environmentDoc 按服务查的工具共用的 environment 参数说明
const environmentDoc = "只看这个环境（deployment.environment.name，结果里的 environment 字段）；不填 = 全部环境。同名服务在几个环境都有数据时用它分开"

// environmentProp 参数里的 environment：说明与长度上限只在这里定（几个工具同一份；模型看到的与服务端校验的是同一份 schema）
func environmentProp(s *jsonschema.Schema) {
	n := maxEnvironmentLen
	s.Properties["environment"].MaxLength = &n
	s.Properties["environment"].Description = environmentDoc
}

// namespaceDoc 按服务查的工具共用的 namespace 参数说明
const namespaceDoc = "服务的命名空间；不填 = 不分命名空间。同名服务在几个命名空间都有时要给，不给会混在一起"

// namespaceProp 参数里的 namespace：说明与长度上限只在这里定
func namespaceProp(s *jsonschema.Schema) {
	n := maxNamespaceLen
	s.Properties["namespace"].MaxLength = &n
	s.Properties["namespace"].Description = namespaceDoc
}

// envFilter 工具参数的环境 → 查询条件：空 = 全部环境（nil）
func envFilter(env string) *string {
	if env == "" {
		return nil
	}
	return &env
}
