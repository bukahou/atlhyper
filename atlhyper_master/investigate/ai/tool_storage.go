package ai

import (
	"context"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/scrub"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// toolMessageRow 一次工具调用的结果 → 库里的一行 tool 消息。
// stored 是底座按留存策略交回的样子（凭据档只有占位）；为 nil 时是失败或没有执行的说明（我们自己写的话，形状档）
func toolMessageRow(convID int64, tr llm.ToolResult, stored *toolbase.Stored, now time.Time) (*database.AIMessage, error) {
	msg := &database.AIMessage{ConversationID: convID, Role: "tool", CreatedAt: now, Sensitivity: toolkit.S0Shape.String()}
	var figure json.RawMessage
	var viewAt *model.AIToolViewAt
	if stored != nil {
		tr.Content, figure = stored.Content, stored.Figure
		msg.ViewPermission, msg.Sensitivity, msg.AccessLabel = stored.Access.Permission, stored.Access.Sensitivity.String(), stored.Label
		if stored.Withheld != nil {
			msg.WithheldReason = string(stored.Withheld.Reason)
			viewAt = stored.Withheld.ViewAt
		}
		if len(stored.Redactions) > 0 {
			b, err := json.Marshal(stored.Redactions)
			if err != nil {
				return nil, err
			}
			msg.Redactions = string(b)
		}
		if !stored.Narrowed.IsZero() {
			b, err := json.Marshal(stored.Narrowed)
			if err != nil {
				return nil, err
			}
			msg.Narrowed = string(b)
		}
	}
	// 带图时图存在同一行（回放给模型时按 llm.ToolResult 解，图被忽略）；没交给 AI 的一步带上「到资源页查看」
	b, err := json.Marshal(storedToolResult{ToolResult: &tr, Figure: figure, ViewAt: viewAt})
	if err != nil {
		return nil, err
	}
	msg.Content = string(b)
	return msg, nil
}

// storedOfMessage 库里一条 tool 消息 → 底座读回的形状。档认不出（不该出现：迁移已回填）时按没存处理（失败即关）
func storedOfMessage(m *database.AIMessage, content string, figure json.RawMessage) toolbase.Stored {
	sens, ok := toolkit.ParseSensitivity(m.Sensitivity)
	st := toolbase.Stored{Content: content, Figure: figure, Access: toolkit.Access{Permission: m.ViewPermission, Sensitivity: sens},
		Label: m.AccessLabel, CreatedAt: m.CreatedAt, Redactions: storedRedactions(m), Narrowed: storedNarrowed(m)}
	switch {
	case m.WithheldReason != "":
		st.Withheld = &toolbase.Withheld{Reason: toolbase.WithheldReason(m.WithheldReason), Label: m.AccessLabel, ViewAt: storedViewAt(m)}
	case !ok:
		st.Withheld = &toolbase.Withheld{Reason: toolbase.WithheldSensitivity, Label: m.AccessLabel}
	}
	return st
}

// viewStored 读回裁剪：底座没接上时按不过期的规则（权限与占位照样裁）
func (s *aiServiceImpl) viewStored(st toolbase.Stored, allow PermissionCheck, now time.Time) toolbase.Stored {
	if s.base != nil {
		return s.base.View(st, allow, now)
	}
	return toolbase.ViewPolicy{}.View(st, allow, now)
}

// viewedToolResult 库里一条 tool 消息按看的人现在的权限裁剪后的结果与图
func (s *aiServiceImpl) viewedToolResult(m *database.AIMessage, tr *llm.ToolResult, allow PermissionCheck, now time.Time) (*MessageToolResult, json.RawMessage) {
	viewed := s.viewStored(storedOfMessage(m, tr.Content, storedFigure(m)), allow, now)
	out := &MessageToolResult{ToolResult: *tr, Withheld: viewed.Withheld, Redacted: scrub.Total(viewed.Redactions), Narrowed: viewed.Narrowed.OrNil()}
	out.Content = viewed.Content
	return out, viewed.Figure
}

// replayMessages 库里的历史 → 发给模型的消息：工具结果按这一次提问人的权限与保留期裁剪；
// 被裁的一步仍成对回放（调用编号不变、不算失败），内容是一句原因
func (s *aiServiceImpl) replayMessages(ctx context.Context, dbMsgs []*database.AIMessage, allow PermissionCheck, now time.Time) []llm.Message {
	messages := make([]llm.Message, 0, len(dbMsgs))
	for _, m := range dbMsgs {
		msg := decodeStoredMessage(m)
		if m.Role == "user" {
			msg.Content = toolbase.ScrubPrompt(ctx, toolbase.ChannelChat, "replay", msg.Content) // 库里存的是原话
		}
		if msg.ToolResult != nil {
			viewed, _ := s.viewedToolResult(m, msg.ToolResult, allow, now)
			tr := viewed.ToolResult
			if viewed.Withheld != nil {
				tr.Content, tr.IsError = toolbase.ReplayText(*viewed.Withheld), false
			} else {
				// 早于出口兜底存下的结果没换过：回放给模型之前补过一遍（已换过的不变）
				tr.Content = toolbase.ScrubPrompt(ctx, toolbase.ChannelChat, "replay", tr.Content)
				if queriedResult(&tr) {
					tr.Content = wrapToolResult(tr.Content)
				}
			}
			msg.ToolResult = &tr
		}
		messages = append(messages, msg)
	}
	return messages
}

// queriedResult 存下的这一条是查来的（成功的，或带失败类别的）；按规则没执行的说明是失败、却没有类别
func queriedResult(tr *llm.ToolResult) bool { return !tr.IsError || tr.ErrorKind != "" }

// storedRedactions 库里一条 tool 消息存下的出口遮挡计数；没有或解析不了为 nil（只是计数，解析不了不影响内容）
func storedRedactions(m *database.AIMessage) []scrub.Count {
	if m.Redactions == "" {
		return nil
	}
	var counts []scrub.Count
	if err := json.Unmarshal([]byte(m.Redactions), &counts); err != nil {
		log.Warn("库里的遮挡计数解析失败", "message", m.ID, "err", err)
		return nil
	}
	return counts
}

// storedNarrowed 库里一条 tool 消息存下的按名单去掉了什么；没有或解析不了为零值（只是计数，解析不了不影响内容）
func storedNarrowed(m *database.AIMessage) command.Narrowing {
	var n command.Narrowing
	if m.Narrowed == "" {
		return n
	}
	if err := json.Unmarshal([]byte(m.Narrowed), &n); err != nil {
		log.Warn("库里的收窄计数解析失败", "message", m.ID, "err", err)
		return command.Narrowing{}
	}
	return n
}
