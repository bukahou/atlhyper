package query

import (
	"context"
	"time"
)

type watchStub struct {
	at  time.Time
	err error
}

func (w watchStub) StartedAt(context.Context, string) (time.Time, error) { return w.at, w.err }

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
