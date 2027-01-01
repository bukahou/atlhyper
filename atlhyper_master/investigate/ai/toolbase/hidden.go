package toolbase

import (
	"fmt"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/model_v3/testtools"
)

// 测试工具名单在工具结果上的规则（只在这一处）：名单命名空间里的对象、来源命中名单前缀的 K8s 事件不交给 AtlHyper 自己的 AI。
// 按结果的 JSON 结构判（字段名 + 实体键 / 服务键的解析），⛔ 不按文本找词；不是 JSON 的结果原样（经 Agent 的列表由 Agent 按随指令带去的名单去掉）。

// hiddenObjectError 点名查到名单里的对象：与查不到同样的回答（⛔ 不透露名单的存在）
func hiddenObjectError(r toolkit.Ref) error {
	if r.Name == "" {
		return fmt.Errorf("%w：命名空间 %s 里没有 %s", toolkit.ErrNotFound, r.Namespace, r.Kind)
	}
	return fmt.Errorf("%w：%s %s/%s", toolkit.ErrNotFound, r.Kind, r.Namespace, r.Name)
}

// namedHidden 调用的参数点名的对象里有没有名单命名空间里的
func namedHidden(refs []toolkit.Ref, l testtools.List) (toolkit.Ref, bool) {
	for _, r := range refs {
		if l.HasNamespace(r.Namespace) {
			return r, true
		}
	}
	return toolkit.Ref{}, false
}
