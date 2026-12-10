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
	case str("fingerprint") != "": // query_errors 按指纹查一种错误：只有编号时写前 8 位（CallTargetNamed 换成名字）
		return shortFingerprint(str("fingerprint"))
	case str("namespace") != "" && str("namespace") != "_cluster": // 只给了命名空间：列一个命名空间里的资源、事件、错误
		return str("namespace")
	}
	return ""
}

// fingerprintShown 只写指纹时写前几位
const fingerprintShown = 8

func shortFingerprint(fp string) string {
	if len(fp) > fingerprintShown {
		return fp[:fingerprintShown]
	}
	return fp
}

// CallTargetNamed 同 CallTarget；对象只是一个错误指纹时，由 name 换成这种错误的名字（name 为 nil 或取不到时仍是指纹的前 8 位）。
// 名字在读回时现取，已存的步骤（只存了参数）同样写得出
func CallTargetNamed(params string, name func(fingerprint string) (string, bool)) string {
	target := CallTarget(params)
	if name == nil || target == "" {
		return target
	}
	var p struct {
		Fingerprint string `json:"fingerprint"`
	}
	if json.Unmarshal([]byte(params), &p) != nil || p.Fingerprint == "" || target != shortFingerprint(p.Fingerprint) {
		return target
	}
	if n, ok := name(p.Fingerprint); ok && n != "" {
		return n
	}
	return target
}
