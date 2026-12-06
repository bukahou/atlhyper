package toolkit

import (
	"encoding/json"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// CallTarget 一次工具调用看的是什么对象（从参数里取，写成 命名空间/名字）；参数里没有对象时为空串。
// 调查步骤与提问页的步骤同一个规则
func CallTarget(params string) string {
	var p map[string]any
	if json.Unmarshal([]byte(params), &p) != nil {
		return ""
	}
	str := func(k string) string {
		v, _ := p[k].(string)
		return v
	}
	join := func(ns, name string) string {
		if ns == "" || ns == "_cluster" {
			return name
		}
		return ns + "/" + name
	}
	for _, k := range []string{"entity_key", "entity"} {
		if key := str(k); key != "" {
			ns, _, name := aiops.SplitEntityKey(key)
			if name == "" {
				return key
			}
			return join(ns, name)
		}
	}
	for _, k := range []string{"service", "name", "entity_name", "involved_name"} {
		if v := str(k); v != "" {
			return join(str("namespace"), v)
		}
	}
	switch {
	case str("domain") != "":
		return str("domain")
	case str("host") != "": // query_routing 的对外域名
		return str("host")
	case str("incident_id") != "":
		return str("incident_id")
	case str("trace_id") != "":
		return str("trace_id")
	case str("repo") != "":
		if path := str("path"); path != "" {
			return str("repo") + "/" + path
		}
		return str("repo")
	}
	return ""
}
