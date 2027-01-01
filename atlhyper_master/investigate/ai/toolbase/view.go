package toolbase

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

// ViewPolicy 读回存下的工具结果的规则（对话消息、续聊回放给模型、调查步骤共用这一份）
type ViewPolicy struct {
	// ContentRetention 内容档原文的保留期；<= 0 = 不过期
	ContentRetention time.Duration
}

// View 按存时的占位、保留期、当前权限裁剪：
// 存时就没存的（凭据档）或已清的照旧是占位；内容档过了保留期是「已过保留期」；当前权限不够看是「权限不够」。
// 被裁时内容与图都不给
func (v ViewPolicy) View(stored Stored, allow toolkit.PermissionCheck, now time.Time) Stored {
	out := stored
	switch {
	case stored.Withheld != nil:
		w := *stored.Withheld
		if w.Reason == WithheldExpired && w.RetentionDays == 0 {
			w.RetentionDays = v.retentionDays()
		}
		out.Withheld = &w
	case stored.Access.Sensitivity == toolkit.S1Content && v.ContentRetention > 0 && !stored.CreatedAt.IsZero() && now.Sub(stored.CreatedAt) > v.ContentRetention:
		out.Withheld = &Withheld{Reason: WithheldExpired, Label: stored.Label, RetentionDays: v.retentionDays()}
	case stored.Access.Permission != toolkit.PermNone && (allow == nil || !allow(stored.Access.Permission)):
		out.Withheld = &Withheld{Reason: WithheldPermission, Label: stored.Label, Permission: stored.Access.Permission}
	default:
		return out
	}
	out.Content, out.Figure = "", nil
	return out
}

func (v ViewPolicy) retentionDays() int {
	return int(v.ContentRetention / (24 * time.Hour))
}

// ReplayText 被裁的一步回放给模型时的内容（调用编号不变、不算失败：部分提供商要求工具调用之后紧跟结果）
func ReplayText(w Withheld) string {
	if w.Reason == WithheldCeiling {
		return ErrWithheld.Error() + "：" + toolkit.LabelName(w.Label) + "（这一步没有执行）"
	}
	reason := "正文不保存，只记了读的是什么"
	switch w.Reason {
	case WithheldPermission:
		reason = "提问人现在的权限看不到"
	case WithheldExpired:
		reason = fmt.Sprintf("过了 %d 天的保留期，原文已清", w.RetentionDays)
	}
	return "这一步的结果已不保留（原因：" + reason + "）"
}
