// Package writinglang 后台写作语言：后台调查、复盘起草、后台摘要与通知、邮件用哪种语言写（全局一项设置，不分集群、不分接收人）。
//
// 对话不看它：对话跟提问人的界面语言。可选的语言只在 wording 一处。
package writinglang

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("WritingLanguage")

// settingKey 设置表里的键（通知接上之前就在用，键名不改）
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
		return string(wording.Default), nil
	}
	var lang string
	if err := json.Unmarshal([]byte(row.Value), &lang); err != nil || !slices.Contains(options(), lang) {
		return "", fmt.Errorf("库里的写作语言认不出：%q", row.Value)
	}
	return lang, nil
}

// Language 现在用哪种语言写；读不到时按默认语言并留痕（⛔ 不因为读不到语言就不发通知）
func (s *Settings) Language(ctx context.Context) wording.Language {
	current, err := s.Current(ctx)
	if err != nil {
		log.Warn("读后台写作语言失败，按默认语言写", "err", err)
		return wording.Default
	}
	lang, _ := wording.Parse(current)
	return lang
}

// options 可选的语言代码
func options() []string {
	var out []string
	for _, lang := range wording.Languages() {
		out = append(out, string(lang))
	}
	return out
}

// View 设置页的样子：现在的语言与可选项（可选项由后端给）
func (s *Settings) View(ctx context.Context) (*model.AIWritingLanguage, error) {
	lang, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	return &model.AIWritingLanguage{Language: lang, Default: string(wording.Default), Options: options()}, nil
}

// Set 改写作语言；不在可选项里时返回 model.ErrWritingLanguageInvalid。by = 改的人（用户 id）
func (s *Settings) Set(ctx context.Context, lang string, by int64) (*model.AIWritingLanguage, error) {
	if !slices.Contains(options(), lang) {
		return nil, fmt.Errorf("%w：%q", model.ErrWritingLanguageInvalid, lang)
	}
	value, err := json.Marshal(lang)
	if err != nil {
		return nil, err
	}
	if err := s.store.Set(ctx, &database.Setting{Key: settingKey, Value: string(value), Description: "后台写作语言：调查、复盘、摘要、通知与邮件", UpdatedBy: by}); err != nil {
		return nil, fmt.Errorf("保存写作语言: %w", err)
	}
	return s.View(ctx)
}
