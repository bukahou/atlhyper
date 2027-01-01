package llm

import "strconv"

// missingToolResult 历史里没有结果的工具调用（提问中途停下、那一条没存上、进程重启）补的结果
const missingToolResult = "没有结果：这一步当时没有做完，或结果没有存下。"

// RepairHistory 把库里读回的历史补成各家接口都收的样子（发给适配层的消息必须满足，见 Request.Messages）：
//   - 从第一条用户消息开始：之前的去掉（第一问没存上时，开头会是助手消息）
//   - 每个调用后面紧跟着它的结果，按调用的先后排；没有结果的补一条「没有结果」（算失败）
//   - 找不到调用的结果去掉：它是工具读来的内容，⛔ 不改成用户说的话
//   - 调用 ID 在整段历史里不重复：重复的（有的厂商不给 ID、由适配层编）从第二次出现起改名，结果跟着改
//
// 本来就合规的历史原样返回
func RepairHistory(history []Message) []Message {
	for len(history) > 0 && history[0].Role != "user" {
		history = history[1:]
	}
	out := make([]Message, 0, len(history))
	used := map[string]bool{}
	for i := 0; i < len(history); i++ {
		msg := history[i]
		if msg.Role == "tool" {
			continue // 紧跟在调用后面的在下面取走了，剩下的都找不到调用
		}
		if len(msg.ToolCalls) == 0 {
			out = append(out, msg)
			continue
		}
		results := map[string][]*ToolResult{} // 紧跟着的结果：调用 ID → 按先后
		for i+1 < len(history) && history[i+1].Role == "tool" {
			i++
			if r := history[i].ToolResult; r != nil {
				results[r.CallID] = append(results[r.CallID], r)
			}
		}
		calls := make([]ToolCall, len(msg.ToolCalls))
		answers := make([]Message, len(msg.ToolCalls))
		for n, call := range msg.ToolCalls {
			result := ToolResult{Name: call.Name, Content: missingToolResult, IsError: true}
			if rs := results[call.ID]; len(rs) > 0 {
				result, results[call.ID] = *rs[0], rs[1:]
			}
			call.ID = unusedID(call.ID, used)
			result.CallID = call.ID
			calls[n], answers[n] = call, Message{Role: "tool", ToolResult: &result}
		}
		msg.ToolCalls = calls
		out = append(append(out, msg), answers...)
	}
	return out
}

// unusedID 没用过就原样用，用过的（或为空的）加序号
func unusedID(id string, used map[string]bool) string {
	unique := id
	for n := 2; unique == "" || used[unique]; n++ {
		unique = id + "_" + strconv.Itoa(n)
	}
	used[unique] = true
	return unique
}
