package cluster

import "testing"

func TestLogSource_Doubled(t *testing.T) {
	for _, c := range []struct {
		container, app int64
		want           bool
	}{
		{900, 880, true}, {460, 900, true},
		{900, 0, false},   // 只从容器收
		{30, 5000, false}, // 只在启动时打几行，别的都用 OpenTelemetry 发
		{19, 19, false},   // 太少，说不出
	} {
		if got := (LogSource{Container: c.container, App: c.app}).Doubled(); got != c.want {
			t.Errorf("容器 %d 条、应用 %d 条：%v", c.container, c.app, got)
		}
	}
}
