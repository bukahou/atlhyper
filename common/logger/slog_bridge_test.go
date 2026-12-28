package logger

import (
	"bytes"
	"strings"
	"testing"
)

// 先拿到 *slog.Logger、之后才 Init：照新的格式、级别与输出写，模块名与 With 加的字段都在
func TestSlog_FollowsLaterInit(t *testing.T) {
	t.Cleanup(func() { Init(Config{}) })
	Init(Config{})
	l := Module("Bridge").Slog().With("provider", "google").WithGroup("g")

	var out bytes.Buffer
	Init(Config{Level: "warn", Format: "json", Output: &out})
	l.Info("不该出现")
	l.Warn("出现一次", "k", "v")
	if got := out.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, `"module":"Bridge","provider":"google","g":{"k":"v"}`) {
		t.Errorf("写出来的是 %s", got)
	}
}
