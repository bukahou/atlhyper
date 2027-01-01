package operations

import (
	"encoding/json"
	"errors"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
	logmodel "AtlHyper/model/log"
)

// 日志正文的守门：容器日志的正文与直接看 Pod 日志同一项权限，要哪一类日志由各入口按权限写进查询（model.LogKindFor）。
// 这里是全部指令都经过的一处：没写的不下发；Station 没照做的不交出去

var errLogKindMissing = errors.New("读日志正文的查询没写要哪一类日志（kind）")

// checkLogKind 读日志正文（或按关键词数条数）的查询必须写明要哪一类日志
func checkLogKind(req *model.CreateCommandRequest) error {
	p, ok := logTextQuery(req)
	if ok && p.Kind == "" {
		return errLogKindMissing
	}
	return nil
}

func logTextQuery(req *model.CreateCommandRequest) (command.QueryLogsParams, bool) {
	var p command.QueryLogsParams
	if req.Action != command.ActionQueryLogs || command.ParseParams(req.Params, &p) != nil {
		return p, false
	}
	return p, p.ReadsBody()
}

// withoutContainerLogs 只要应用日志的查询，结果里没有回执（containerLogs）= 旧版 Station 不认这一项、照旧两类都给：
// 列表去掉没有服务名的那几条；按关键词数的减不出来，里面有它们时整个不给。有回执的、不是这种查询的原样
func withoutContainerLogs(req *model.CreateCommandRequest, res *command.Result) *command.Result {
	p, ok := logTextQuery(req)
	if !ok || p.Kind != command.LogKindApp || res == nil || !res.Success {
		return res
	}
	withheld := func(why string) *command.Result {
		out := *res
		out.Success, out.Output, out.Code, out.Error = false, "", command.CodeRejected, why
		return &out
	}
	if p.SubAction == command.LogsHistogram {
		var h logmodel.HistogramResult
		if json.Unmarshal([]byte(res.Output), &h) != nil {
			return withheld("日志柱图解析不了")
		}
		if h.ContainerLogs == nil && slices.ContainsFunc(h.Services, func(s logmodel.ServiceEnvCount) bool { return s.Service == "" }) {
			return withheld("这个集群的 Station 版本较旧，分不开容器日志：升级之后才能按关键词统计")
		}
		return res
	}
	// 每条照原样留着（AI 的结果每条多一个去掉了几个属性），只看有没有服务名
	var page map[string]json.RawMessage
	var logs []json.RawMessage
	if json.Unmarshal([]byte(res.Output), &page) != nil || page["containerLogs"] == nil && json.Unmarshal(page["logs"], &logs) != nil {
		return withheld("日志列表解析不了")
	}
	if page["containerLogs"] != nil {
		return res
	}
	kept := slices.DeleteFunc(slices.Clone(logs), func(raw json.RawMessage) bool {
		var e struct {
			ServiceName string `json:"serviceName"`
		}
		return json.Unmarshal(raw, &e) != nil || e.ServiceName == ""
	})
	if len(kept) == len(logs) {
		return res
	}
	var total int64
	if json.Unmarshal(page["total"], &total) != nil {
		return withheld("日志列表的总数解析不了")
	}
	page["logs"], _ = json.Marshal(kept)
	page["total"], _ = json.Marshal(total - int64(len(logs)-len(kept)))
	b, err := json.Marshal(page)
	if err != nil {
		return withheld("日志列表写不出来")
	}
	out := *res
	out.Output = string(b)
	return &out
}
