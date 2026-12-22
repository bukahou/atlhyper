package toolkit

import (
	"encoding/json"
	"strings"

	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

// 测试工具名单在交给 AtlHyper 自己的 AI 的结构化数据上的规则（只在这一处；工具结果与调查上下文的快照共用）：
// 名单命名空间里的对象、来源命中名单前缀的 K8s 事件去掉；对象上键命中注解前缀的注解去掉（对象本身照留）。
// 按 JSON 结构判（字段名 + 键的命名空间段），⛔ 不按文本找词。

// namespaceFields 值是命名空间名的字段
var namespaceFields = []string{"namespace", "subjectNamespace", "involvedNamespace", "targetNamespace", "claimRefNamespace", "namespaceName", "k8s.namespace.name"}

// keyFields 值是以命名空间开头的键（命名空间/类型/名字 的实体键，或 命名空间/名字 的服务键）的字段
var keyFields = []string{"entityKey", "subject", "rootCause", "entity", "subjectKey", "serviceKey", "service", "backend", "key"}

// refObjectFields 值是「指向一个对象」的子对象：它的命名空间就是这一条的命名空间
var refObjectFields = []string{"metadata", "summary", "involvedObject", "regarding", "subject", "entity", "target", "ref", "workload", "resource", "attributes"}

// eventSourceFields 值是事件关联对象的子对象：按它的 apiVersion 比来源前缀
var eventSourceFields = []string{"involvedObject", "regarding"}

// namespaceListFields 值是「命名空间本身」的列表：其中名字在名单里的那一项去掉
var namespaceListFields = []string{"namespaces"}

// HideTestTools 去掉 JSON 文本里属于名单的条目与命中注解前缀的注解；返回处理后的文本、去掉了什么（条目计 Rows、注解计 Fields）、
// 整份本身是不是名单里的对象。名单为空或不是 JSON 时原样
func HideTestTools(text string, l testtools.List) (string, command.Narrowing, bool) {
	var n command.Narrowing
	if l.IsEmpty() {
		return text, n, false
	}
	var root any
	if err := json.Unmarshal([]byte(text), &root); err != nil {
		return text, n, false
	}
	if m, ok := root.(map[string]any); ok && objectHidden(m, l) {
		return "", n, true
	}
	n.Fields = l.DropAnnotations(root)
	root, n.Rows = pruneHidden(root, "", l)
	if n.IsZero() {
		return text, n, false
	}
	b, err := json.Marshal(root)
	if err != nil {
		return text, command.Narrowing{}, false
	}
	return string(b), n, false
}

// HideTestToolsIn 一个结构体（如集群快照）按同一条规则去掉名单里的条目与命中的注解，返回去掉后的副本与去掉了什么；名单为空或没去掉什么时返回 src 本身
func HideTestToolsIn[T any](src *T, l testtools.List) (*T, command.Narrowing) {
	if src == nil || l.IsEmpty() {
		return src, command.Narrowing{}
	}
	b, err := json.Marshal(src)
	if err != nil {
		return src, command.Narrowing{}
	}
	out, n, _ := HideTestTools(string(b), l)
	if n.IsZero() {
		return src, n
	}
	var copied T
	if err := json.Unmarshal([]byte(out), &copied); err != nil {
		return src, command.Narrowing{}
	}
	return &copied, n
}

// pruneHidden 递归去掉数组里属于名单的条目、以名单命名空间为键的表项；parent 是这个值所在的字段名
func pruneHidden(v any, parent string, l testtools.List) (any, int) {
	dropped := 0
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if l.HasNamespace(k) {
				delete(x, k)
				dropped++
				continue
			}
			var n int
			x[k], n = pruneHidden(child, k, l)
			dropped += n
		}
	case []any:
		kept := x[:0]
		for _, item := range x {
			if itemHidden(item, parent, l) {
				dropped++
				continue
			}
			pruned, n := pruneHidden(item, "", l)
			dropped += n
			kept = append(kept, pruned)
		}
		return kept, dropped
	}
	return v, dropped
}

// itemHidden 数组里的一项属不属于名单：命名空间名、以命名空间开头的键，或指向名单里对象的条目
func itemHidden(item any, parent string, l testtools.List) bool {
	switch x := item.(type) {
	case string:
		return l.HasNamespace(x) || keyHidden(x, l)
	case map[string]any:
		if contains(namespaceListFields, parent) && namedNamespaceHidden(x, l) {
			return true
		}
		return objectHidden(x, l)
	}
	return false
}

// namedNamespaceHidden 命名空间列表里的一项：它自己的名字（或 summary 里的名字）在名单里
func namedNamespaceHidden(m map[string]any, l testtools.List) bool {
	if name, _ := m["name"].(string); l.HasNamespace(name) {
		return true
	}
	for _, key := range []string{"summary", "metadata"} {
		sub, _ := m[key].(map[string]any)
		if name, _ := sub["name"].(string); l.HasNamespace(name) {
			return true
		}
	}
	return false
}

// objectHidden 一个对象属不属于名单：自己的命名空间字段、键、指向的对象在名单命名空间里，或是来源命中前缀的事件
func objectHidden(m map[string]any, l testtools.List) bool {
	if fieldsHidden(m, l) {
		return true
	}
	for _, key := range refObjectFields {
		if ref, ok := m[key].(map[string]any); ok && fieldsHidden(ref, l) {
			return true
		}
	}
	for _, key := range eventSourceFields {
		ref, _ := m[key].(map[string]any)
		if apiVersion, _ := ref["apiVersion"].(string); l.HasEventSource(apiVersion) {
			return true
		}
	}
	return false
}

// fieldsHidden 这个对象自己的命名空间字段、键字段在名单里
func fieldsHidden(m map[string]any, l testtools.List) bool {
	for _, key := range namespaceFields {
		if s, ok := m[key].(string); ok && l.HasNamespace(s) {
			return true
		}
	}
	for _, key := range keyFields {
		if s, ok := m[key].(string); ok && keyHidden(s, l) {
			return true
		}
	}
	return false
}

// keyHidden 以命名空间开头的键（实体键、服务键，「命名空间/……」）：第一段在名单里
func keyHidden(s string, l testtools.List) bool {
	ns, _, ok := strings.Cut(s, "/")
	return ok && l.HasNamespace(ns)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
