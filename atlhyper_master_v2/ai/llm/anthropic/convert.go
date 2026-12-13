// atlhyper_master_v2/ai/llm/anthropic/convert.go
// llm 抽象层 ↔ Claude Messages 接口的请求转换
package anthropic

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master_v2/ai/llm"

	anthropicsdk "github.com/anthropics/anthropic-sdk-go/v2"
)

// skippedToolResult 原样回放的那一轮里被工具循环截掉的调用：补这条结果（Claude 要求每个 tool_use 都有结果）
const skippedToolResult = "未执行：本轮工具调用过多，已截断"

// buildParams 组装一次请求。思考方式按模型默认（当前型号为自适应），强度按 req.Thinking（effortFor）；不传采样参数（新型号拒收）。
func buildParams(model string, req *llm.Request) (anthropicsdk.MessageNewParams, error) {
	params := anthropicsdk.MessageNewParams{
		Model:     anthropicsdk.Model(model),
		MaxTokens: maxOutputTokens,
		Messages:  convertMessages(req.Messages),
		// 请求级自动缓存：断点落在最后一个可缓存块上，工具循环的下一轮从缓存读之前的全部内容
		CacheControl: anthropicsdk.NewCacheControlEphemeralParam(),
	}
	if effort, ok := effortFor(model, req.Thinking); ok {
		params.OutputConfig = anthropicsdk.OutputConfigParam{Effort: effort}
	}
	if req.SystemPrompt != "" {
		// 断点：工具定义 + 系统提示词（同一角色的请求之间不变）
		params.System = []anthropicsdk.TextBlockParam{{
			Text:         req.SystemPrompt,
			CacheControl: anthropicsdk.NewCacheControlEphemeralParam(),
		}}
	}

	tools := req.Tools
	if len(tools) == 0 {
		// 这一轮不给工具（例如最后一轮要求直接作答），但历史里有工具往来：
		// Claude 要求含 tool_use / tool_result 的请求带上工具定义 ⇒ 按名字补上，并声明这一轮不许调用
		if seen := toolsSeenIn(req.Messages); len(seen) > 0 {
			tools = seen
			params.ToolChoice = anthropicsdk.ToolChoiceUnionParam{OfNone: &anthropicsdk.ToolChoiceNoneParam{}}
		}
	}
	if len(tools) > 0 {
		converted, err := convertTools(tools)
		if err != nil {
			return params, err
		}
		params.Tools = converted
		if choice, ok := toolChoiceFor(model, req.ToolChoice); ok {
			params.ToolChoice = choice
		}
	}
	return params, nil
}

// lowEffortModels 接受 output_config.effort = "low" 的型号（effort 是 GA 参数，取值 low / medium / high / xhigh / max）。
// 没登记的型号不发：Haiku 4.5、Sonnet 4.5 这类老型号收到 effort 会 400
var lowEffortModels = map[string]bool{
	"claude-haiku-5-5":  true,
	"claude-sonnet-5-5": true,
	"claude-sonnet-5":   true,
	"claude-sonnet-4-6": true,
	"claude-opus-5-5":   true,
	"claude-opus-5":     true,
	"claude-opus-4-8":   true,
	"claude-opus-4-7":   true,
	"claude-opus-4-6":   true,
	"claude-fable-5":    true,
	"claude-fable-5-1":  true,
	"claude-fable-5-2":  true,
}

// effortFor 通用层的思考强度 → Claude 的 output_config.effort；不需要带时 ok = false（默认强度：不发，请求与原来相同）。
// 只调强度、不改思考方式（不发 thinking）：新型号对 disabled 与 budget_tokens 回 400
func effortFor(model string, level llm.ThinkingLevel) (anthropicsdk.OutputConfigEffort, bool) {
	if level == llm.ThinkingMinimal && lowEffortModels[model] {
		return anthropicsdk.OutputConfigEffortLow, true
	}
	return "", false
}

// forcedToolChoiceModels 接受强制选工具（tool_choice 为 tool）的型号；思考开着时也接受。
// Opus 5.5、Sonnet 5.5、Fable 5.1 / 5.2、Mythos 5.1 / 5.2 对强制选工具直接 400；没登记的型号按不能强制处理（400 会让整次调用失败）
var forcedToolChoiceModels = map[string]bool{
	"claude-haiku-5-5": true,
	"claude-opus-5":    true,
	"claude-fable-5":   true,
}

// toolChoiceFor 通用层的工具要求 → Claude 的 tool_choice；不需要带时 ok = false。
// 只能调某个工具：能强制的型号按名字强制；不能强制的按自动发、限一次只调一个（调用方照样只执行那个工具）
func toolChoiceFor(model string, c llm.ToolChoice) (anthropicsdk.ToolChoiceUnionParam, bool) {
	switch c.Mode {
	case llm.ToolChoiceNone:
		return anthropicsdk.ToolChoiceUnionParam{OfNone: &anthropicsdk.ToolChoiceNoneParam{}}, true
	case llm.ToolChoiceRequired:
		if forcedToolChoiceModels[model] {
			return anthropicsdk.ToolChoiceUnionParam{OfTool: &anthropicsdk.ToolChoiceToolParam{
				Name: c.Name, DisableParallelToolUse: anthropicsdk.Bool(true),
			}}, true
		}
		return anthropicsdk.ToolChoiceUnionParam{OfAuto: &anthropicsdk.ToolChoiceAutoParam{DisableParallelToolUse: anthropicsdk.Bool(true)}}, true
	}
	return anthropicsdk.ToolChoiceUnionParam{}, false
}

// ==================== 消息 ====================

// validToolUseID Claude 只认这种工具调用 ID
var validToolUseID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// convertMessages 把 llm 消息转成 Claude 的消息：
//   - 同一轮的工具结果并进一条用户消息；连续同角色的消息合并成一条；开头的 assistant 消息去掉（须从用户消息开始）
//   - 工具调用与结果配对：没有结果的调用去掉，找不到调用的结果改成文字（历史按条数截断后会出现，Claude 直接 400）
//   - 不合法的工具调用 ID 重写，调用与结果同步改
//   - 带着本 provider ProviderTurn 的 assistant 消息原样回放（思考块带签名，不能改）；
//     其中没有结果的工具调用（被工具循环截掉的）补一条「未执行」的结果
func convertMessages(msgs []llm.Message) []anthropicsdk.MessageParam {
	b := &messageBuilder{ids: map[string]string{}, used: map[string]bool{}}
	answered := answeredToolCalls(msgs)

	var pending []string // 原样回放的那一轮里还没等到结果的调用
	flushPending := func() {
		for _, id := range pending {
			b.addUser(anthropicsdk.NewToolResultBlock(id, skippedToolResult, true))
		}
		pending = nil
	}

	for index, msg := range msgs {
		if msg.Role != "tool" {
			flushPending()
		}
		switch msg.Role {
		case "assistant":
			if turn, ok := replayableTurn(msg.ProviderTurn); ok {
				b.addAssistant(turn.Content...)
				for _, id := range toolUseIDsOf(turn.Content) {
					b.keepID(id)
					if !answered[index][id] {
						pending = append(pending, id)
					}
				}
				continue
			}
			var blocks []anthropicsdk.ContentBlockParamUnion
			if msg.Content != "" {
				blocks = append(blocks, anthropicsdk.NewTextBlock(msg.Content))
			}
			for _, call := range msg.ToolCalls {
				if !answered[index][call.ID] {
					continue
				}
				blocks = append(blocks, anthropicsdk.NewToolUseBlock(b.idFor(call.ID), toolInput(call), call.Name))
			}
			b.addAssistant(blocks...)

		case "tool":
			if msg.ToolResult == nil {
				continue
			}
			result := msg.ToolResult
			content := result.Content
			if content == "" {
				content = "（无输出）"
			}
			if pairedWithCall(msgs, index) {
				b.addUser(anthropicsdk.NewToolResultBlock(b.idFor(result.CallID), content, result.IsError))
				pending = removeID(pending, result.CallID)
			} else {
				b.addUser(anthropicsdk.NewTextBlock(fmt.Sprintf("（工具 %s 的结果）%s", result.Name, content)))
			}

		case "user":
			if msg.Content != "" {
				b.addUser(anthropicsdk.NewTextBlock(msg.Content))
			}
		}
	}
	flushPending()
	return b.dropLeadingAssistant()
}

// messageBuilder 逐条追加消息，连续同角色合并；维护工具调用 ID 的重写表
type messageBuilder struct {
	messages []anthropicsdk.MessageParam
	ids      map[string]string // 原 ID → 发给 Claude 的 ID
	used     map[string]bool   // 已占用的 ID（防止重写出的 ID 撞上原有的）
}

func (b *messageBuilder) addUser(blocks ...anthropicsdk.ContentBlockParamUnion) {
	if len(blocks) == 0 {
		return
	}
	if last := len(b.messages) - 1; last >= 0 && b.messages[last].OfUser != nil {
		b.messages[last].OfUser.Content = append(b.messages[last].OfUser.Content, blocks...)
		return
	}
	b.messages = append(b.messages, anthropicsdk.NewUserMessage(blocks...))
}

func (b *messageBuilder) addAssistant(blocks ...anthropicsdk.ContentBlockParamUnion) {
	if len(blocks) == 0 {
		return
	}
	if last := len(b.messages) - 1; last >= 0 && b.messages[last].OfAssistant != nil {
		b.messages[last].OfAssistant.Content = append(b.messages[last].OfAssistant.Content, blocks...)
		return
	}
	b.messages = append(b.messages, anthropicsdk.NewAssistantMessage(blocks...))
}

// keepID 登记一个原样使用的 ID（回放的那一轮由 Claude 生成，必然合法）
func (b *messageBuilder) keepID(id string) {
	b.ids[id] = id
	b.used[id] = true
}

// idFor 返回发给 Claude 的 ID：合法的原样用，不合法的重写成 call_N（同一原 ID 始终映射到同一个）
func (b *messageBuilder) idFor(original string) string {
	if id, ok := b.ids[original]; ok {
		return id
	}
	id := original
	if !validToolUseID.MatchString(id) || b.used[id] {
		for n := len(b.ids); ; n++ {
			id = "call_" + strconv.Itoa(n)
			if !b.used[id] {
				break
			}
		}
	}
	b.ids[original] = id
	b.used[id] = true
	return id
}

// dropLeadingAssistant 去掉开头的 assistant 消息（历史截断后可能以它开头）
func (b *messageBuilder) dropLeadingAssistant() []anthropicsdk.MessageParam {
	out := b.messages
	for len(out) > 0 && out[0].OfAssistant != nil {
		out = out[1:]
	}
	return out
}

// replayableTurn 取出本 provider 产生的整轮回答（别的 provider 留下的类型对不上，按普通消息处理）
func replayableTurn(turn any) (*anthropicsdk.AssistantMessageParam, bool) {
	param, ok := turn.(anthropicsdk.MessageParam)
	if !ok || param.OfAssistant == nil || len(param.OfAssistant.Content) == 0 {
		return nil, false
	}
	return param.OfAssistant, true
}

func toolUseIDsOf(blocks []anthropicsdk.ContentBlockParamUnion) []string {
	var ids []string
	for _, block := range blocks {
		if block.OfToolUse != nil {
			ids = append(ids, block.OfToolUse.ID)
		}
	}
	return ids
}

// answeredToolCalls 每条 assistant 消息里「后面紧跟着结果」的调用：answered[下标][调用 ID]。
// 结果必须紧跟在调用之后（中间只能是别的工具结果）。
func answeredToolCalls(msgs []llm.Message) map[int]map[string]bool {
	answered := map[int]map[string]bool{}
	for index, msg := range msgs {
		if msg.Role != "assistant" {
			continue
		}
		set := map[string]bool{}
		for next := index + 1; next < len(msgs) && msgs[next].Role == "tool"; next++ {
			if r := msgs[next].ToolResult; r != nil {
				set[r.CallID] = true
			}
		}
		answered[index] = set
	}
	return answered
}

// pairedWithCall 判断 msgs[index]（工具结果）是否紧跟在发起它的那条 assistant 消息之后
func pairedWithCall(msgs []llm.Message, index int) bool {
	id := msgs[index].ToolResult.CallID
	for previous := index - 1; previous >= 0; previous-- {
		switch msgs[previous].Role {
		case "tool":
			continue
		case "assistant":
			if turn, ok := replayableTurn(msgs[previous].ProviderTurn); ok {
				for _, use := range toolUseIDsOf(turn.Content) {
					if use == id {
						return true
					}
				}
				return false
			}
			for _, call := range msgs[previous].ToolCalls {
				if call.ID == id {
					return true
				}
			}
			return false
		default:
			return false
		}
	}
	return false
}

func removeID(ids []string, id string) []string {
	out := ids[:0]
	for _, v := range ids {
		if v != id {
			out = append(out, v)
		}
	}
	return out
}

// toolInput 工具调用参数（JSON 对象）；解析不了时用空对象（Claude 要求 input 是对象）
func toolInput(call llm.ToolCall) any {
	var input map[string]any
	if err := json.Unmarshal([]byte(call.Params), &input); err != nil || input == nil {
		if call.Params != "" && call.Params != "{}" {
			log.Warn("工具调用参数解析失败，按空参数发送", "tool", call.Name, "err", err)
		}
		return map[string]any{}
	}
	return input
}

// ==================== 工具 ====================

// toolsSeenIn 历史里出现过的工具（只有名字）：这一轮不给工具、但历史里有工具往来时补上定义用
func toolsSeenIn(msgs []llm.Message) []llm.ToolDefinition {
	seen := map[string]bool{}
	var defs []llm.ToolDefinition
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			defs = append(defs, llm.ToolDefinition{Name: name})
		}
	}
	for _, msg := range msgs {
		for _, call := range msg.ToolCalls {
			add(call.Name)
		}
		if turn, ok := replayableTurn(msg.ProviderTurn); ok {
			for _, block := range turn.Content {
				if block.OfToolUse != nil {
					add(block.OfToolUse.Name)
				}
			}
		}
	}
	return defs
}

// convertTools 转换工具定义（参数是 JSON Schema：properties / required 放进对应字段，其余原样带上）。
// 结构按定义里的键顺序发出去（见 orderedObject）
func convertTools(tools []llm.ToolDefinition) ([]anthropicsdk.ToolUnionParam, error) {
	converted := make([]anthropicsdk.ToolUnionParam, 0, len(tools))
	for _, tool := range tools {
		schema := anthropicsdk.ToolInputSchemaParam{}
		if len(tool.Parameters) > 0 {
			parsed, err := decodeOrdered(tool.Parameters)
			if err != nil {
				return nil, fmt.Errorf("工具 %s 的参数定义不是合法 JSON: %w", tool.Name, err)
			}
			fields, ok := parsed.(*orderedObject)
			if !ok {
				return nil, fmt.Errorf("工具 %s 的参数定义不是 JSON 对象", tool.Name)
			}
			if tool.Strict {
				if err := strictSchema(fields); err != nil {
					return nil, fmt.Errorf("工具 %s 不能按 strict 发：%w", tool.Name, err)
				}
			}
			for _, key := range fields.keys {
				value := fields.values[key]
				switch key {
				case "type": // 固定是 object
				case "properties":
					schema.Properties = value
				case "required":
					list, _ := value.([]any)
					for _, name := range list {
						if text, ok := name.(string); ok {
							schema.Required = append(schema.Required, text)
						}
					}
				default:
					if schema.ExtraFields == nil {
						schema.ExtraFields = map[string]any{}
					}
					schema.ExtraFields[key] = value
				}
			}
		}
		if schema.Properties == nil {
			// 没有参数的工具（以及按历史补上的工具）也要有 input_schema：全空时 SDK 会省掉这个字段，Claude 回 400
			schema.Properties = map[string]any{}
		}
		wire := anthropicsdk.ToolParam{Name: tool.Name, InputSchema: schema}
		if tool.Description != "" {
			wire.Description = anthropicsdk.String(tool.Description)
		}
		if tool.Strict {
			wire.Strict = anthropicsdk.Bool(true)
		}
		converted = append(converted, anthropicsdk.ToolUnionParam{OfTool: &wire})
	}
	return converted, nil
}

// strictUnsupported Claude 的 strict 工具不支持的约束：发出去之前去掉、写进说明（服务端照常按完整结构校验）
var strictUnsupported = []string{"minLength", "maxLength", "pattern", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum",
	"multipleOf", "minItems", "maxItems", "uniqueItems", "minProperties", "maxProperties"}

// strictSchema 就地改成 strict 能用的结构：去掉不支持的约束（写进说明，模型照样看得到上限），每个对象都要 additionalProperties: false。
// 按 JSON Schema 的结构往下走（properties 里是字段名 → 子结构，不能当关键字处理）。
// 任意键的对象（additionalProperties 是结构或 true）在 strict 下只能交 {}：报错，不悄悄改成空对象
func strictSchema(node *orderedObject) error {
	var dropped []string
	for _, key := range strictUnsupported {
		if value, ok := node.get(key); ok {
			text, err := json.Marshal(value)
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			dropped = append(dropped, key+": "+string(text))
			node.remove(key)
		}
	}
	if len(dropped) > 0 {
		note := "{" + strings.Join(dropped, ", ") + "}"
		if desc, _ := node.values["description"].(string); desc != "" {
			note = desc + "\n\n" + note
		}
		node.set("description", note)
	}
	if ap, ok := node.get("additionalProperties"); ok && ap != false {
		return fmt.Errorf("任意键的对象（additionalProperties = %v）strict 下只能为空，要把键列成 properties", ap)
	}
	var children []*orderedObject
	if props, ok := node.values["properties"].(*orderedObject); ok {
		node.set("additionalProperties", false)
		for _, name := range props.keys {
			if child, ok := props.values[name].(*orderedObject); ok {
				children = append(children, child)
			}
		}
	} else if node.values["type"] == "object" {
		node.set("additionalProperties", false)
	}
	if items, ok := node.values["items"].(*orderedObject); ok {
		children = append(children, items)
	}
	for _, key := range []string{"anyOf", "allOf", "oneOf"} {
		if list, ok := node.values[key].([]any); ok {
			for _, item := range list {
				if child, ok := item.(*orderedObject); ok {
					children = append(children, child)
				}
			}
		}
	}
	for _, key := range []string{"$defs", "definitions"} {
		if defs, ok := node.values[key].(*orderedObject); ok {
			for _, name := range defs.keys {
				if child, ok := defs.values[name].(*orderedObject); ok {
					children = append(children, child)
				}
			}
		}
	}
	for _, c := range children {
		if err := strictSchema(c); err != nil {
			return err
		}
	}
	return nil
}
