package toolbase

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

// 工具返回里的时间：调用方给了显示时区（对话、分析、复盘）就换到那个时区、带偏移；没给（MCP）原样
func TestInvokeLocalizesTimesForModel(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("没有时区数据")
	}
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[struct{}]{
		Name: "when", Description: "时间", Permission: "base.read", Sensitivity: toolkit.S0Shape,
		Handler: func(context.Context, string, struct{}) (string, error) {
			return `{"startedAt":"2026-12-07T13:10:14Z","note":"17:09 发布"}`, nil
		},
	}))
	b, err := NewToolBase(reg, &memAudit{}, Options{Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatal(err)
	}
	withZone := chatAlice
	withZone.TimeZone = tokyo
	res, err := b.Invoke(context.Background(), withZone, Call{Name: "when", Params: `{}`})
	if err != nil || res.ForModel != `{"startedAt":"2026-12-07T22:10:14+09:00","note":"17:09 发布"}` {
		t.Errorf("换到显示时区：%+v %v", res, err)
	}
	res, err = b.Invoke(context.Background(), chatAlice, Call{Name: "when", Params: `{}`})
	if err != nil || res.ForModel != `{"startedAt":"2026-12-07T13:10:14Z","note":"17:09 发布"}` {
		t.Errorf("没给时区原样：%+v %v", res, err)
	}
}
