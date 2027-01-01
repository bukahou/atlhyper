package querytest

import (
	"context"
	"time"
)

type WatchStub struct {
	At  time.Time
	Err error
}

func (w WatchStub) StartedAt(context.Context, string) (time.Time, error) { return w.At, w.Err }

func Deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
