package llmtest

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// 2b. 工具参数一次到达（没有文字）
func checkWholeToolCall(t *testing.T, a Adapter) {
	reply := Reply{
		ToolCall: &ToolCallReply{
			ID:           "call_contract_02",
			Name:         "get_events",
			ArgFragments: []string{`{"namespace":"kube-system","limit":20}`},
		},
		Finished: true,
		Usage:    llm.Usage{InputTokens: 260, OutputTokens: 12},
	}
	checkCompleted(t, a, reply)
}

// longToolArgs 一次到达的长参数：交报告、复盘时就有这么长，读流时一行装得下（按行读的缺省上限是 64 KB）
const longToolArgs = 200 << 10

// 2b'. 很长的参数一次到达，全在一行里
func checkLongToolCall(t *testing.T, a Adapter) {
	reply := Reply{
		ToolCall: &ToolCallReply{
			ID:           "call_contract_03",
			Name:         "submit_report",
			ArgFragments: []string{`{"report":"` + strings.Repeat("a", longToolArgs) + `"}`},
		},
		Finished: true,
		Usage:    llm.Usage{InputTokens: 300, OutputTokens: 9000},
	}
	checkCompleted(t, a, reply)
}
