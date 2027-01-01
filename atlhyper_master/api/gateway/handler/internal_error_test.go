package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/common/logger/loggertest"
)

// 回 500 的两种写法：页面拿到的一样；日志一种写原因、一种只写是哪一步；看的人走了不算出错
func TestInternalError_WhatIsLogged(t *testing.T) {
	logs, stdout := loggertest.CaptureExport(t)
	secret := errors.New("decrypt api key sk-not-a-real-one: bad padding")
	write := func(f func(http.ResponseWriter, string, error), err error) string {
		rec := httptest.NewRecorder()
		f(rec, "读取 AI 提供商失败", err)
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("状态 %d", rec.Code)
		}
		return strings.TrimSpace(rec.Body.String())
	}
	open, hidden := write(WriteInternalError, errors.New("database is locked")), write(WriteInternalErrorNoCause, secret)
	if want := `{"error":"读取 AI 提供商失败","code":"internal"}`; open != want || hidden != want {
		t.Errorf("给页面的：\n%s\n%s", open, hidden)
	}
	write(WriteInternalErrorNoCause, context.Canceled)
	got := logs.Records()
	if len(got) != 3 || got[0].Attrs["err"] != "database is locked" || got[1].Level != slog.LevelError || got[1].Message != "读取 AI 提供商失败" {
		t.Errorf("日志：%+v", got)
	}
	if strings.Contains(stdout.String(), "sk-not-a-real-one") {
		t.Errorf("原因里可能带凭据的不写原文：%s", stdout)
	}
	if got[2].Level != slog.LevelInfo {
		t.Errorf("看的人走了不算出错：%+v", got[2])
	}
}
