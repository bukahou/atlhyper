//go:build !linux && !darwin

package sqlitefile

import "errors"

// Holder 开着一个库的别的进程
type Holder struct {
	Held bool
	PID  int
}

// HeldByOther 这个平台上判断不了
func HeldByOther(string) (Holder, error) {
	return Holder{}, errors.ErrUnsupported
}
