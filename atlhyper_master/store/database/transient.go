package database

import (
	"context"
	"errors"
)

// IsTransientWriteError 判断一次写入失败是否是「暂时性」的：过一会儿重试有望成功。
//
// 暂时性失败指写锁被占住等不到，或等锁期间超时。
// 典型场景是存储卡顿：正在落盘的那次写入占着锁，其余写入全部等到超时。
// 约束冲突、语法错误等不属于此类，重试也不会成功。
//
// 等不到写锁由各种数据库自己认（Engine.IsLockTimeout）：错误带着是哪家驱动给的，所以挨个问登记过的，不用知道库是哪一种
func IsTransientWriteError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	for _, engine := range engines {
		if engine.IsLockTimeout(err) {
			return true
		}
	}
	return false
}
