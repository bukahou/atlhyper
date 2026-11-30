package middleware

import (
	"context"
	"sync"
)

// auditNote 处理函数在执行过程中补给审计的信息（目前只有下发的指令编号）。
// 审计中间件在调用处理函数前放进请求上下文，处理函数返回后读出写进记录。
type auditNote struct {
	mu        sync.Mutex
	commandID string
}

type auditNoteKey struct{}

func withAuditNote(ctx context.Context) (context.Context, *auditNote) {
	note := &auditNote{}
	return context.WithValue(ctx, auditNoteKey{}, note), note
}

// RecordCommandID 把这次请求下发的指令编号记进审计。
// 请求没有经过审计中间件时什么也不做，处理函数不必关心自己有没有被审计。
func RecordCommandID(ctx context.Context, commandID string) {
	note, ok := ctx.Value(auditNoteKey{}).(*auditNote)
	if !ok {
		return
	}
	note.mu.Lock()
	note.commandID = commandID
	note.mu.Unlock()
}

func (n *auditNote) CommandID() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.commandID
}
