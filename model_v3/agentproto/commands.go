package agentproto

import "AtlHyper/model_v3/command"

// 取指令（GET /agent/commands，长轮询）。每个话题里有两类指令：会改集群的一条一条做、先后不变；只读的互不相干，
// 可以同时跑几条，上限由主控给。代理按类各开一条长轮询；只会旧写法的代理（只带 topic）两类都按先后一条一条取。
const (
	// TopicOps 页面发起的操作与查询
	TopicOps = "ops"
	// TopicAI AI 的工具调用
	TopicAI = "ai"

	// ParamReads 取值 ReadsSeparate 时，只读指令另有一条长轮询在取，这一条不给它们（旧版主控不认识这个参数，照旧全给）
	ParamReads    = "reads"
	ReadsSeparate = "separate"
	// ParamCheck 只问只读指令能不能分开取、同时几条：立刻返回，不带指令
	ParamCheck = "check"
)

// ReadsTopic 只取这个话题里的只读指令。旧版主控不认识它，回 400 —— 代理据此照旧一条一条取
func ReadsTopic(topic string) string { return topic + "-reads" }

// CommandResponse 取指令的响应
type CommandResponse struct {
	HasCommand bool             `json:"hasCommand"`
	Command    *command.Command `json:"command,omitempty"`
	// MaxParallel 只读指令最多同时跑几条；只在取只读指令时给
	MaxParallel int `json:"maxParallel,omitempty"`
}
