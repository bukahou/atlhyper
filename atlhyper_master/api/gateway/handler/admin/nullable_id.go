package admin

import (
	"encoding/json"
	"time"
)

// nullableID 区分请求体里的三种写法：没写这个字段（Set=false，不改）、写了 null（清除）、写了一个数（换成它）。
// 用 *int64 接收时 null 与「没写」都成了 nil，清除就做不到了。
type nullableID struct {
	Set   bool
	Value *int64
}

func (n *nullableID) UnmarshalJSON(raw []byte) error {
	n.Set = true
	if string(raw) == "null" {
		n.Value = nil
		return nil
	}
	var id int64
	if err := json.Unmarshal(raw, &id); err != nil {
		return err
	}
	n.Value = &id
	return nil
}

// isClockTime 是否为 24 小时制的 HH:MM
func isClockTime(s string) bool {
	_, err := time.Parse("15:04", s)
	return err == nil && len(s) == 5
}
