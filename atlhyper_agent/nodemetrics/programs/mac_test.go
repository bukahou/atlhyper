package programs

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestMacReader(t *testing.T) {
	const header = "  PID      TIME    RSS COMM\n"
	listed, whole := "", MacWhole{Cores: 4, Memory: 8 << 30}
	r := OpenMac(func() ([]byte, error) { return []byte(header + listed), nil }, func() (MacWhole, bool) { return whole, whole.Busy > 0 })
	say := func(at time.Time) string {
		t.Helper()
		readings, err := r.Read(at)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, one := range readings {
			line := fmt.Sprintf("%s %.3g:", strings.TrimPrefix(one.Metric, "process."), one.Total)
			for _, row := range one.Rows {
				line += fmt.Sprintf(" %s=%.3g", row.Key.Program, row.Value)
			}
			out = append(out, line)
		}
		return strings.Join(out, "\n")
	}
	start := time.Unix(0, 0)
	listed = "    1   1:00.00  10240 launchd\n  300  10:00.00 1048576 Google Chrome He\n  301   0:10.00 1048576 Google Chrome He\n"
	if got := say(start); got != "" {
		t.Errorf("整台的还没有读到，说不出：%s", got)
	}
	whole.Busy = 1000
	if got, want := say(start), "memory.usage 8.59e+09: Google Chrome He=2.15e+09 launchd=1.05e+07"; got != want {
		t.Errorf("头一次只有内存\n有 %s\n要 %s", got, want)
	}
	// 300 用了 12 秒；301 没了，它的编号给了 python3：用的全是这一段里的
	whole.Busy = 1030
	listed = "    1   1:00.00  10240 launchd\n  300  10:12.00 1048576 Google Chrome He\n  301   0:06.00  20480 python3\n  302   0:03.00  20480 <b>rm -rf /</b>\n"
	if got, want := say(start.Add(15*time.Second)), "cpu.utilization 0.5: Google Chrome He=0.2 python3=0.1"; got != want {
		t.Errorf("有 %s\n要 %s", got, want)
	}
	// 列出来的加起来比整台的多：照加起来的
	whole.Busy = 1031
	listed = "  300  10:42.00 1048576 Google Chrome He\n"
	if got, want := say(start.Add(30*time.Second)), "cpu.utilization 0.5: Google Chrome He=0.5"; got != want {
		t.Errorf("有 %s\n要 %s", got, want)
	}
	listed = ""
	if _, err := r.Read(start.Add(45 * time.Second)); err == nil {
		t.Error("一行都认不出不当成没有程序在用")
	}
}

func TestMacSeconds(t *testing.T) {
	for text, want := range map[string]float64{"0:00.05": 0.05, "123:45.60": 7425.6, "1:02:03.5": 3723.5, "2-01:00:00": 176400} {
		if got, err := macSeconds(text); err != nil || got < want-1e-6 || got > want+1e-6 {
			t.Errorf("%s = %v %v，要 %v", text, got, err, want)
		}
	}
	if _, err := macSeconds("TIME"); err == nil {
		t.Error("表头不是时间")
	}
}
