package observe

import (
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// logSources 两种来源各有几条；说不出来时为 null（正按另一种筛着）
type logSources struct {
	App       *int64 `json:"app"`
	Container *int64 `json:"container"`
}

// logSourcesOf 没有服务名的是容器输出，其余是应用自己报的
func logSourcesOf(kind string, h *logmodel.HistogramResult) logSources {
	switch kind {
	case command.LogKindApp:
		return logSources{App: &h.Total, Container: h.ContainerLogs}
	case command.LogKindContainer:
		return logSources{Container: &h.Total}
	}
	var container int64
	for _, s := range h.Services {
		if s.Service == "" {
			container += s.Count
		}
	}
	app := h.Total - container
	return logSources{App: &app, Container: &container}
}

// logSourceOf 要哪一种来源：没有点名的看这个人读得到哪些；readsText 时（读正文、按关键词数）点名要容器输出的要 pod.logs.read。
// 写错的写 400、没有权限的写 403，ok 为假
func logSourceOf(w http.ResponseWriter, r *http.Request, asked string, readsText bool) (string, bool) {
	allowed := command.LogKindAll
	if readsText {
		allowed = handler.LogKindOf(r)
	}
	switch asked {
	case "":
		if !readsText {
			return "", true
		}
		return allowed, true
	case command.LogKindApp:
		return asked, true
	case command.LogKindContainer:
		if allowed != command.LogKindAll {
			handler.WriteViewError(w, http.StatusForbidden, handler.CodeForbiddenField, "看容器输出的正文要 pod.logs.read")
			return "", false
		}
		return asked, true
	}
	writeInvalidQuery(w, "kind 只能是 app（应用日志）或 container（容器输出）；不带时两类都要")
	return "", false
}
