package llm

import (
	"reflect"
	"testing"
)

func asks(content string, ids ...string) Message {
	m := Message{Role: "assistant", Content: content}
	for _, id := range ids {
		m.ToolCalls = append(m.ToolCalls, ToolCall{ID: id, Name: "look", Params: "{}"})
	}
	return m
}

func gives(id, content string) Message {
	return Message{Role: "tool", ToolResult: &ToolResult{CallID: id, Name: "look", Content: content}}
}

func missing(id string) Message {
	return Message{Role: "tool", ToolResult: &ToolResult{CallID: id, Name: "look", Content: missingToolResult, IsError: true}}
}

func says(role, content string) Message { return Message{Role: role, Content: content} }

func TestRepairHistory(t *testing.T) {
	cases := []struct {
		name string
		in   []Message
		want []Message
	}{
		{"本来就成对：原样", []Message{says("user", "问"), asks("查", "a", "b"), gives("a", "1"), gives("b", "2"), says("assistant", "答")},
			[]Message{says("user", "问"), asks("查", "a", "b"), gives("a", "1"), gives("b", "2"), says("assistant", "答")}},
		{"停在一轮中间：一个有结果、一个没有", []Message{says("user", "问"), asks("查", "a", "b"), gives("a", "1"), says("user", "再问")},
			[]Message{says("user", "问"), asks("查", "a", "b"), gives("a", "1"), missing("b"), says("user", "再问")}},
		{"结果一条都没有，后面没有别的消息", []Message{says("user", "问"), asks("", "a")}, []Message{says("user", "问"), asks("", "a"), missing("a")}},
		{"找不到调用的结果去掉", []Message{says("user", "问"), gives("x", "孤立的"), asks("查", "a"), gives("a", "1"), gives("y", "不是这一轮的"), says("assistant", "答")},
			[]Message{says("user", "问"), asks("查", "a"), gives("a", "1"), says("assistant", "答")}},
		{"结果隔着别的消息：不算这个调用的", []Message{says("user", "问"), asks("查", "a"), says("user", "再问"), gives("a", "晚到的")},
			[]Message{says("user", "问"), asks("查", "a"), missing("a"), says("user", "再问")}},
		{"同一轮两个调用同一个 ID：按先后配", []Message{says("user", "问"), asks("", "call_look", "call_look"), gives("call_look", "1"), gives("call_look", "2")},
			[]Message{says("user", "问"), asks("", "call_look", "call_look_2"), gives("call_look", "1"), gives("call_look_2", "2")}},
		{"开头不是用户消息：去掉到第一条用户消息为止", []Message{asks("", "a"), gives("a", "1"), says("assistant", "没存上提问的那次回答"), says("user", "再问")},
			[]Message{says("user", "再问")}},
		{"各轮重复用同一个 ID", []Message{says("user", "问"), asks("", "c_1"), gives("c_1", "1"), asks("", "c_1", "c_1_2"), gives("c_1", "2"), gives("c_1_2", "3")},
			[]Message{says("user", "问"), asks("", "c_1"), gives("c_1", "1"), asks("", "c_1_2", "c_1_2_2"), gives("c_1_2", "2"), gives("c_1_2_2", "3")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := append([]Message(nil), c.in...)
			got := RepairHistory(c.in)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("得到 %s\n应为 %s", dump(got), dump(c.want))
			}
			if !reflect.DeepEqual(c.in, before) {
				t.Error("改到了传进来的历史")
			}
			if again := RepairHistory(got); !reflect.DeepEqual(again, got) {
				t.Errorf("再过一遍应不变：%s", dump(again))
			}
		})
	}
}

func dump(msgs []Message) string {
	s := ""
	for _, m := range msgs {
		s += "\n  " + m.Role + " " + m.Content
		for _, c := range m.ToolCalls {
			s += " →" + c.ID
		}
		if m.ToolResult != nil {
			s += " ←" + m.ToolResult.CallID + " " + m.ToolResult.Content
		}
	}
	return s
}
