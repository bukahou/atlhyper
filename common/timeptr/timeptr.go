// Package timeptr 可以没有的时刻：内存里用零值、库与接口里用空指针，这里是两种写法的互换。
package timeptr

import "time"

// OrNil 零值给 nil，别的给它的地址（一份拷贝）
func OrNil(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

// OrZero nil 给零值，别的给它指着的时刻
func OrZero(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return *at
}
