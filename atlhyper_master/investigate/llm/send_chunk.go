package llm

import (
	"context"
	"time"
)

// SendChunk 适配层往流里发一段。返回 false 表示已取消，适配层应停止读上游并返回：
// 调用方取消后只再读一小会儿（ReadStream 里的 DrainUsage），这时留下一块带取消原因的收尾，⛔ 不一直阻塞
func SendChunk(ctx context.Context, ch chan<- *Chunk, chunk *Chunk) bool {
	return SendChunkKnowing(ctx, ch, chunk, chunk.Usage)
}

// SendChunkKnowing 同 SendChunk；known 是到这时已知的用量（没有为 nil），取消时随收尾那一块带回：被打断的调用也计费
func SendChunkKnowing(ctx context.Context, ch chan<- *Chunk, chunk *Chunk, known *Usage) bool {
	if offerChunk(ctx, ch, chunk) {
		return true
	}
	leaveCanceled(ctx, ch, known)
	return false
}

// offerChunk 发一段；取消时返回 false，什么也不留
func offerChunk(ctx context.Context, ch chan<- *Chunk, chunk *Chunk) bool {
	select {
	case ch <- chunk:
		return true
	case <-ctx.Done():
		return false
	}
}

// leaveWait 取消后等缓冲区腾出位置的上限：读的一方收到取消会马上把缓冲读空，等不到说明没人再读
const leaveWait = 500 * time.Millisecond

// leaveCanceled 取消后留下收尾的一块
func leaveCanceled(ctx context.Context, ch chan<- *Chunk, known *Usage) {
	last := &Chunk{Type: ChunkError, Error: ctx.Err(), Usage: known}
	select {
	case ch <- last:
		return
	default:
	}
	timer := time.NewTimer(leaveWait)
	defer timer.Stop()
	select {
	case ch <- last:
	case <-timer.C:
	}
}
