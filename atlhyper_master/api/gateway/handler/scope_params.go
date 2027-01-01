// 读请求里可选的参数：环境、环境组、命名空间。

package handler

import (
	"net/http"

	"AtlHyper/model/apm"
)

// maxEnvParamLen env 参数的长度上限（与 Agent 指令的上限一致）
const maxEnvParamLen = 128

// envParam 查询参数 env：不带 = nil（全部环境）；带了（含空值 env=，表示未标环境）= 指向它。超长时 ok 为假
func envParam(r *http.Request) (env *string, ok bool) {
	return optionalParam(r, "env", maxEnvParamLen)
}

// EnvGroupInvalid env_group 写得不对时给看的人的一句
const EnvGroupInvalid = "env_group 要写成 production、dev 这样的一组"

// EnvGroupParam 查询参数 env_group：只看这一组环境的（apm.EnvGroupOf）；不带 = 空串（全部）。不认识的写法时 ok 为假
func EnvGroupParam(r *http.Request) (group string, ok bool) {
	group = r.URL.Query().Get("env_group")
	return group, group == "" || apm.ValidEnvGroup(group)
}

// namespaceParam 可选的 namespace 参数（与 env 同一种写法：没有 = 不分命名空间，namespace= 是没有命名空间的）
func namespaceParam(r *http.Request) (namespace *string, ok bool) {
	return optionalParam(r, "namespace", maxNamespaceParamLen)
}

// maxNamespaceParamLen K8s 命名空间名的上限（服务命名空间按同一个上限）
const maxNamespaceParamLen = 253

// optionalParam 可选参数：没有为 nil；有（含空串）时给它的值；超过 limit 个字节 ok = false
func optionalParam(r *http.Request, name string, limit int) (v *string, ok bool) {
	q := r.URL.Query()
	if !q.Has(name) {
		return nil, true
	}
	s := q.Get(name)
	return &s, len(s) <= limit
}
