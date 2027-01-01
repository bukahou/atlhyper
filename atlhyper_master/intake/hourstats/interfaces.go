// Package hourstats 按整点小时算好的统计：已经过去的小时不会再变，算一次存下来；长的时间范围（一天、七天）由各小时合出来，
// 只向 Agent 现查没有存下的那几段（头尾不满一小时的，与最近还没定下来的）。
//
// 它站在「向 Agent 查询」的那一层：Service 自己就是一个 CommandRunner，认得出来、够长、存着的够用的查询由它合出结果，
// 其余原样下发。所以服务列表、详情、依赖图、每页的结论、AI 的 query_service 拿到的是同一份数。
//
// 存着的不够用、Agent 不认得、现查的那几段出错，都退回原来的整段现查：最坏与没有它时一样。
//
// 服务、机器、网址这三份另作更长的历史：按小时留 90 天、按天留 1 年（天数见 history.KeepHours、history.KeepDays）。
// 过了 ClickHouse 的保留期就算不出第二遍，所以存下之后只会因为多了数据而更正，不会因为 ClickHouse 里少了而重算（frozen.go）。
package hourstats

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/command"
)

var log = logger.Module("HourStats")

// CommandRunner 下发指令并等结果（operations.CommandService 满足；Service 自己也满足）
type CommandRunner interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

// AgentLister 各集群的 Agent（datahub.Store 满足）：后台只备在线的集群
type AgentLister interface {
	ListAgents() ([]agentmodel.AgentInfo, error)
}
