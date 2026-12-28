// Package loggertest 测试里接住交给出口的日志（出口的替身），用来核对导出的那一份里有什么、没有什么
package loggertest

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"

	"AtlHyper/common/logger"
)

// Exported 交给出口的一条日志：字段按「组.键」展开（WithAttrs 带进来的也在里面）
type Exported struct {
	Message string
	Level   slog.Level
	Attrs   map[string]string
}

// Capture 出口的替身
type Capture struct {
	mu      *sync.Mutex
	records *[]Exported
	attrs   []slog.Attr
	group   string
}

// CaptureExport 本地输出写进返回的 buf（text、info），出口换成 Capture；测试结束时摘掉出口、恢复默认
func CaptureExport(t testing.TB) (*Capture, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	logger.Init(logger.Config{Level: "info", Format: "text", Output: &buf})
	c := &Capture{mu: &sync.Mutex{}, records: &[]Exported{}}
	logger.SetExport(c)
	t.Cleanup(func() {
		logger.SetExport(nil)
		logger.Init(logger.Config{})
	})
	return c, &buf
}

// Find 正文等于 message 的第一条
func (c *Capture) Find(message string) (Exported, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range *c.records {
		if r.Message == message {
			return r, true
		}
	}
	return Exported{}, false
}

// Records 到现在为止交给出口的全部
func (c *Capture) Records() []Exported {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(*c.records)
}

func (c *Capture) Enabled(context.Context, slog.Level) bool { return true }

func (c *Capture) Handle(_ context.Context, r slog.Record) error {
	out := Exported{Message: r.Message, Level: r.Level, Attrs: map[string]string{}}
	for _, a := range c.attrs {
		flatten(out.Attrs, "", a)
	}
	r.Attrs(func(a slog.Attr) bool {
		flatten(out.Attrs, c.group, a)
		return true
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	*c.records = append(*c.records, out)
	return nil
}

func (c *Capture) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *c
	for _, a := range attrs {
		next.attrs = append(append([]slog.Attr(nil), next.attrs...), slog.Attr{Key: c.group + a.Key, Value: a.Value})
	}
	return &next
}

func (c *Capture) WithGroup(name string) slog.Handler {
	next := *c
	next.group = c.group + name + "."
	return &next
}

func flatten(out map[string]string, prefix string, a slog.Attr) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		for _, g := range v.Group() {
			flatten(out, prefix+a.Key+".", g)
		}
		return
	}
	out[prefix+a.Key] = v.String()
}
