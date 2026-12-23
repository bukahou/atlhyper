package world

import (
	"encoding/json"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// fieldsOf 按对象的内容写出 managedFields 的字段集合（f: 与 k: 开头的键），同一个 key 只算一次：
// 同一个工作负载的 Pod 字段集合都一样
func (w *World) fieldsOf(key string, content any) *metav1.FieldsV1 {
	w.mu.RLock()
	raw := w.fields[key]
	w.mu.RUnlock()
	if raw == nil {
		raw = mustJSON(fieldSet(decoded(content)))
		w.mu.Lock()
		w.fields[key] = raw
		w.mu.Unlock()
	}
	return &metav1.FieldsV1{Raw: raw}
}

func decoded(content any) any {
	var out any
	if err := json.Unmarshal(mustJSON(content), &out); err != nil {
		panic(err)
	}
	return out
}

func mustJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

// fieldSet 对象写成 f:<字段>；列表里带 name / type / ip 的元素写成 k:{"name":"…"}，其余列表整段归一个管理者
func fieldSet(v any) map[string]any {
	out := map[string]any{}
	switch t := v.(type) {
	case map[string]any:
		if len(t) > 0 {
			out["."] = map[string]any{}
		}
		for k, child := range t {
			out["f:"+k] = fieldSet(child)
		}
	case []any:
		for _, item := range t {
			element, ok := item.(map[string]any)
			if !ok {
				return map[string]any{}
			}
			for _, id := range []string{"name", "type", "ip", "containerPort", "mountPath"} {
				if value, has := element[id]; has {
					out[fmt.Sprintf("k:{%q:%s}", id, mustJSON(value))] = fieldSet(element)
					break
				}
			}
		}
	}
	return out
}
