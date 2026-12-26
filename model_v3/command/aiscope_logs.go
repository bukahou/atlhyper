// aiscope_logs.go 日志搜索的结果交给 AI 之前按名单收窄（名单在 aiscope.go）。

package command

import (
	"encoding/json"
	"fmt"

	logmodel "AtlHyper/model_v3/log"
)

// AILogEntry 交给 AI 的一条日志：按名单收窄过，带去掉了几个属性（页面的查询不收窄，用的是 logmodel.Entry）
type AILogEntry struct {
	logmodel.Entry
	DroppedAttributes int `json:"droppedAttributes,omitempty"`
}

// AILogResult 交给 AI 的一次日志搜索结果（与 logmodel.QueryResult 同形，每条多一个去掉的个数）
type AILogResult struct {
	Logs   []AILogEntry    `json:"logs"`
	Total  int64           `json:"total"`
	Facets logmodel.Facets `json:"facets"`
	// FacetsFailed 分布这一次没查到（logmodel.QueryResult 的同名字段）
	FacetsFailed bool `json:"facetsFailed,omitempty"`
	// ContainerLogs 只要应用日志时另有几条容器日志没给（logmodel.QueryResult 的同名字段）
	ContainerLogs *int64 `json:"containerLogs,omitempty"`
}

// NarrowLogEntryForAI 按名单收窄一条日志：属性与资源里名单外的键去掉，exception.message 截到 AILogTextRunes；
// 返回这一次去掉了几个（已收窄过的再过一遍为 0）
func NarrowLogEntryForAI(e *logmodel.Entry) int {
	return narrowAttributes(e.Attributes) + narrowAttributes(e.Resource)
}

// NarrowLogsForAI 一次日志搜索的结果逐条收窄（执行方用）；返回交给 AI 的结果与一共去掉的属性个数
func NarrowLogsForAI(res *logmodel.QueryResult) (*AILogResult, int) {
	out := &AILogResult{Logs: make([]AILogEntry, len(res.Logs)), Total: res.Total, Facets: res.Facets, FacetsFailed: res.FacetsFailed, ContainerLogs: res.ContainerLogs}
	total := 0
	for i := range res.Logs {
		e := AILogEntry{Entry: res.Logs[i]}
		e.DroppedAttributes = NarrowLogEntryForAI(&e.Entry)
		total += e.DroppedAttributes
		out.Logs[i] = e
	}
	return out, total
}

// NarrowLogResultForAI 交给 AI 的日志结果（AILogResult 的 JSON；旧版 Agent 给的是 logmodel.QueryResult，同形）逐条再收窄；
// 每条的 droppedAttributes 累加，返回收窄后的 JSON 与这一次去掉的属性个数。不是日志结果的 JSON 报错
func NarrowLogResultForAI(raw []byte) ([]byte, int, error) {
	var res AILogResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, 0, fmt.Errorf("%w：日志结果解析失败: %v", ErrNotAIObject, err)
	}
	dropped := 0
	for i := range res.Logs {
		n := NarrowLogEntryForAI(&res.Logs[i].Entry)
		res.Logs[i].DroppedAttributes += n
		dropped += n
	}
	if dropped == 0 {
		return raw, 0, nil
	}
	out, err := json.Marshal(res)
	if err != nil {
		return nil, 0, err
	}
	return out, dropped, nil
}
