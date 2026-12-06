package toolkit

import (
	"slices"
	"testing"
)

func TestMentionedNames_WholeTokensOnly(t *testing.T) {
	names := []string{"query_logs", "query_traces", "get_incident"}
	cases := map[string][]string{
		"且 query_logs 在该时段没有任何日志":                 {"query_logs"},
		"先用query_traces看链路，再 get_incident。":       {"query_traces", "get_incident"},
		"query_logs_v2 不是工具；my_query_logs 也不是":     nil,
		"查了日志，这段时间查不到这个服务的日志":                    nil,
		"「query_logs」与（query_logs）只算一次":            {"query_logs"},
	}
	for text, want := range cases {
		got := MentionedNames(text, names)
		if !slices.Equal(got, want) {
			t.Errorf("%q：%v，要 %v", text, got, want)
		}
	}
}
