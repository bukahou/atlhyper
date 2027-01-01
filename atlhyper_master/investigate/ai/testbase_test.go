package ai

import (
	"context"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/store/database"
)

func allowEverything(string) bool { return true }

// testCaller 测试里的对话调用方（全部权限）
func testCaller() toolbase.Caller {
	return toolbase.Caller{Actor: toolbase.UserActor(7, "alice", 1), Channel: toolbase.ChannelChat, Allow: allowEverything, Via: toolbase.ViaConversation(7)}
}

type memAuditSink struct {
	mu   sync.Mutex
	rows []*database.AuditLog
}

func (a *memAuditSink) Create(_ context.Context, e *database.AuditLog) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rows = append(a.rows, e)
	return nil
}

// testBase 测试里的底座（审计写进内存）
func testBase(t *testing.T, reg *toolkit.Registry) toolbase.Base {
	t.Helper()
	b, err := toolbase.NewToolBase(reg, &memAuditSink{}, toolbase.Options{ContentRetention: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// testToMessage 有全部权限的人读回一条消息
func testToMessage(m *database.AIMessage) *Message {
	return (&aiServiceImpl{}).toMessage(m, allowEverything, time.Now())
}
