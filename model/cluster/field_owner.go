package cluster

import "time"

// 工作负载上会被方案改的字段在 FieldManager.Fields 里的写法：Agent 从 managedFields 的字段集合里挑出这几种报上来，
// Master 按它认「这个字段最后是谁写的」。两边只用这里的几个函数拼，⛔ 不各写一份

const FieldReplicas = "spec.replicas"

// FieldImage 一个容器的镜像
func FieldImage(container string) string { return "containers." + container + ".image" }

// FieldResource 一个容器的一项资源（part 是 requests / limits，key 是 cpu / memory）
func FieldResource(container, part, key string) string {
	return "containers." + container + "." + part + "." + key
}

// FieldAnnotation 对象自己的一个注解（只报写指令留下的标记）
func FieldAnnotation(key string) string { return "annotations." + key }

// ManagerOf 管着这个字段的管理者里最后写的那一个；没有（旧版 Agent 不报字段、字段没人管）时为 nil
func ManagerOf(managers []FieldManager, field string) *FieldManager {
	var last *FieldManager
	for i := range managers {
		m := &managers[i]
		if !m.owns(field) {
			continue
		}
		if last == nil || timeOf(m).After(timeOf(last)) {
			last = m
		}
	}
	return last
}

func (m *FieldManager) owns(field string) bool {
	for _, f := range m.Fields {
		if f == field {
			return true
		}
	}
	return false
}

func timeOf(m *FieldManager) time.Time {
	if m.Time == nil {
		return time.Time{}
	}
	return *m.Time
}
