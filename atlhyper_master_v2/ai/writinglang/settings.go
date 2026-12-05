// Package writinglang 后台调查、复盘起草、后台摘要用哪种语言写（全局一项设置，不分集群）。
//
// 对话不看它：对话跟提问人的界面语言。可选的语言与给模型的写法只在 ai/prompts 一处。
package writinglang

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// settingKey 设置表里的键
const settingKey = "ai.writing_language"

// Store 设置的存取（database.SettingsRepository 满足）
type Store interface {
	Get(ctx context.Context, key string) (*database.Setting, error)
	Set(ctx context.Context, setting *database.Setting) error
}

// Settings 写作语言的读与改
type Settings struct {
	store Store
}

// NewWritingLanguageSettings 建写作语言设置
func NewWritingLanguageSettings(store Store) *Settings {
	return &Settings{store: store}
}

// Current 现在用哪种语言写：没设过是默认语言；库里的值认不出时报错（调用方按默认语言写并留痕）
func (s *Settings) Current(ctx context.Context) (string, error) {
	row, err := s.store.Get(ctx, settingKey)
	if err != nil {
		return "", fmt.Errorf("读写作语言: %w", err)
	}
	if row == nil {
		return prompts.DefaultWritingLanguage, nil
	}
	var lang string
	if err := json.Unmarshal([]byte(row.Value), &lang); err != nil || !slices.Contains(prompts.WritingLanguages(), lang) {
		return "", fmt.Errorf("库里的写作语言认不出：%q", row.Value)
	}
	return lang, nil
}

// View 设置页的样子：现在的语言与可选项（可选项由后端给）
func (s *Settings) View(ctx context.Context) (*model.AIWritingLanguage, error) {
	lang, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	return &model.AIWritingLanguage{Language: lang, Default: prompts.DefaultWritingLanguage, Options: prompts.WritingLanguages()}, nil
}

// Set 改写作语言；不在可选项里时返回 model.ErrWritingLanguageInvalid。by = 改的人（用户 id）
func (s *Settings) Set(ctx context.Context, lang string, by int64) (*model.AIWritingLanguage, error) {
	if !slices.Contains(prompts.WritingLanguages(), lang) {
		return nil, fmt.Errorf("%w：%q", model.ErrWritingLanguageInvalid, lang)
	}
	value, err := json.Marshal(lang)
	if err != nil {
		return nil, err
	}
	if err := s.store.Set(ctx, &database.Setting{Key: settingKey, Value: string(value), Description: "后台调查与复盘的写作语言", UpdatedBy: by}); err != nil {
		return nil, fmt.Errorf("保存写作语言: %w", err)
	}
	return s.View(ctx)
}
