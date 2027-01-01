package portable

import (
	"encoding/json"
	"fmt"
	"sync"

	"AtlHyper/common/logger"
)

var columnLog = logger.Module("Database")

// jsonColumn 存成 JSON 的一列是哪一行的哪一列：读不出来时写进日志
type jsonColumn struct {
	table  string
	row    any
	column string
}

// unreadableNoted 已经写过日志的坏列：同一处坏了会被一遍遍读到，只写一次
var unreadableNoted sync.Map

// decode 列值 → into；读不出来时写一行日志、返回 false，into 不保证是什么。一行坏数据不让整个列表读不到，由调用方定怎么算
func (c jsonColumn) decode(text string, into any) bool {
	err := json.Unmarshal([]byte(text), into)
	if err == nil {
		return true
	}
	at := fmt.Sprintf("%s/%v/%s", c.table, c.row, c.column)
	if _, noted := unreadableNoted.LoadOrStore(at, true); !noted {
		columnLog.Error("库里的一列读不出来", "table", c.table, "row", c.row, "column", c.column, "err", err)
	}
	return false
}

// stringMap 列值 → map（恒非 nil）；读不出来时为空
func (c jsonColumn) stringMap(text string) map[string]string {
	decoded := map[string]string{}
	if !c.decode(text, &decoded) || decoded == nil {
		return map[string]string{}
	}
	return decoded
}

// listColumn 列值 → 切片（恒非 nil）；ok 为 false 时读不出来，空着的一份不是「一个都没有」
func listColumn[T any](c jsonColumn, text string) (list []T, ok bool) {
	ok = c.decode(text, &list)
	if !ok || list == nil {
		list = []T{}
	}
	return list, ok
}
