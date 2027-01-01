package clickhouse

import (
	"context"
	"errors"
	"sync/atomic"

	chdriver "github.com/ClickHouse/clickhouse-go/v2"

	"AtlHyper/common/logger"
)

const (
	// maxQueryMemory 一条查询在 ClickHouse 上最多用多少内存：到了只有这一条失败。ClickHouse 常由几套环境共用，
	// 不设的话一条查询能用满整个 ClickHouse，那时大家的查询都会失败。ClickHouse 自己的上限更小时按它算（见 NewClient 的 queryMemory）。留得宽：整段现查 7 天的拓扑要把两份段表对在一起，
	// 平时由存下的小时合、用不到它，刚装上还没备齐时要靠它
	maxQueryMemory = 4 << 30
	// codeReadonly 只读用户改不了设置（ClickHouse 的错误码 READONLY）
	codeReadonly = 164
)

// memoryLimit 每条查询带上的内存上限。接的是别处的 ClickHouse、用户又只读到连设置都改不了时，不带（记一次告警），查询照常
type memoryLimit struct {
	off atomic.Bool
	// perQuery 一条查询最多用多少（字节）；0 = maxQueryMemory
	perQuery int64
}

func (l *memoryLimit) apply(ctx context.Context) context.Context {
	if l.off.Load() {
		return ctx
	}
	return chdriver.Context(ctx, chdriver.WithSettings(l.settings()))
}

func (l *memoryLimit) settings() chdriver.Settings {
	most := int64(maxQueryMemory)
	if l.perQuery > 0 {
		most = min(most, l.perQuery)
	}
	spillAfter := most / 2 // 聚合、排序用到这么多内存时改用磁盘接着做，慢一些但做得完
	return chdriver.Settings{
		"max_memory_usage":                   most,
		"max_bytes_before_external_group_by": spillAfter,
		"max_bytes_before_external_sort":     spillAfter,
	}
}

// refused 这次失败是不是因为用户不能改设置；是的话以后都不带
func (l *memoryLimit) refused(err error) bool {
	var ex *chdriver.Exception
	if !errors.As(err, &ex) || ex.Code != codeReadonly {
		return false
	}
	if !l.off.Swap(true) {
		logger.Warn("ClickHouse 的用户是只读的，设不了每条查询的内存上限，之后不带", "err", err)
	}
	return true
}
