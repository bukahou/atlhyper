package investigation

import (
	"context"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
)

// WritingLanguageSource 后台调查与复盘用哪种语言写（writinglang.Settings 满足）
type WritingLanguageSource interface {
	Current(ctx context.Context) (string, error)
}

// SetWritingLanguage 接上写作语言的设置；不接时按默认语言写
func (e *Enricher) SetWritingLanguage(src WritingLanguageSource) { e.writing = src }

// writingLanguageLine 附在调查、复盘起草、后台摘要的用户消息末尾的一行（系统提示词逐字不变）
func (e *Enricher) writingLanguageLine(ctx context.Context) string {
	return prompts.WritingLanguageLine(e.writingLanguage(ctx))
}

// writingLanguage 现在用哪种语言写。读设置失败时按默认语言写并留痕（⛔ 不因为读不到语言就不调查）
func (e *Enricher) writingLanguage(ctx context.Context) string {
	lang := prompts.DefaultWritingLanguage
	if e.writing != nil {
		if got, err := e.writing.Current(ctx); err != nil {
			log.Warn("读写作语言失败，按默认语言写", "err", err)
		} else {
			lang = got
		}
	}
	return lang
}
