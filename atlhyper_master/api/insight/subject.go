package insight

// logsSubject 主体是整个集群的错误日志：它只有一份，名字是内部的写法，页面按类型写，⛔ 不把名字交出去当名字
const logsSubject = "logs"

// withSubject 一句话里说的是哪一起的主体：类型一起给，页面据此写没有名字的那一种
func withSubject(params map[string]any, subjectType, name string) map[string]any {
	params["subject"], params["subjectType"] = name, subjectType
	return params
}

// subjectShown 按钮上写的主体名；没有名字的那一种为空串（按钮用不带名字的写法）
func subjectShown(subjectType, name string) string {
	if subjectType == logsSubject {
		return ""
	}
	return name
}
