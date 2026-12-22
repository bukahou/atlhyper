package command

import "time"

// WriteGuard 一次写操作的护栏，由执行方在真正写的那一步自己核对（G9：不假设上游核对过，也不假设只来一次）
type WriteGuard struct {
	// CommandID 指令号：与改动同一次写入记在对象的注解上。对象上已是它 = 这条已经写过，不再写
	CommandID string
	// IssuedAt 指令建立的时刻（主控的钟）。对象上记着更晚的指令 = 这条来晚了，分不清之前写没写过，不写
	IssuedAt time.Time
	// Expect 期望改的是哪一个对象；nil = 不核对是不是期望的那一个（核对与写入之间对象不能变，这一条不带期望也管）
	Expect *TargetExpect
}

// Guard 这条指令写的时候要核对什么
func (c *Command) Guard() WriteGuard {
	return WriteGuard{CommandID: c.ID, IssuedAt: c.CreatedAt, Expect: c.Expect}
}
