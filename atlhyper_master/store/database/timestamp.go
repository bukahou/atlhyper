package database

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Stamp 时间写进库、或拿来跟库里的时间比较时的统一格式：UTC 的 RFC 3339（秒精度，Z 结尾）。
// 库里的时间列都按这一种格式存（见 sqlite/schema/00002），字符串比较与排序才对。
func Stamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// unreadableStamps 已经写过日志的读法：同一处坏了会被一遍遍读到，只写一次
var unreadableStamps sync.Map

// ReadStamp 列值 → 时间；空串是没有写过，读不出来时写一行日志（同一处读法只写一次），两种都是 ok 为假、零值。
// 一行坏数据不让整个列表读不到，由调用方定怎么算。日志里的 at 是哪个文件哪一行在读，照它找得到是哪张表的哪一列
func ReadStamp(text string) (at time.Time, ok bool) {
	if text == "" {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		reader := stampReader()
		if _, noted := unreadableStamps.LoadOrStore(reader, true); !noted {
			log.Error("库里的时刻读不出来", "at", reader, "err", err)
		}
		return time.Time{}, false
	}
	return at, true
}

// stampReader 是哪一行代码在读：往上找第一个不在 portable/stamp_columns.go（各张表共用的读法）里的
func stampReader() string {
	pcs := make([]uintptr, 8)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	for {
		f, more := frames.Next()
		if file := filepath.Base(f.File); !more || file != "stamp_columns.go" {
			return fmt.Sprintf("%s:%d", file, f.Line)
		}
	}
}
