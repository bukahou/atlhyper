//go:build realmac

package realmac

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/metrics"
)

// programs 让 root 跑一个一直用着 CPU、带着参数的程序：没有特权的那个用户看得到它的名字与用量，看不到参数
func (m *outsideMac) programs(t *testing.T) {
	const argument = "not-for-anyone-else"
	busy := exec.Command("sudo", "sh", "-c", "exec yes "+argument+" > /dev/null")
	if err := busy.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		shell(t, "sudo pkill -x yes || true")
		_ = busy.Wait()
	})
	eventually(t, 3*time.Minute, func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		highest, seen := map[string]float64{}, map[string]bool{}
		for _, p := range m.program {
			who := fmt.Sprintf("%s %v %v", strings.TrimPrefix(p.metric, "process."), p.labels[metrics.AttrProgramKind], p.labels[metrics.AttrProgramName])
			highest[who], seen[p.metric] = max(highest[who], p.value), true
			if text := fmt.Sprint(p.labels); strings.Contains(text, argument) {
				t.Fatalf("参数送出来了：%s", text)
			}
		}
		used := highest["cpu.utilization program yes"]
		if used < 0.05 || !seen[metrics.MetricProgramMemory] {
			return fmt.Errorf("root 跑的 yes 用了 %.2f，收到过的：%v", used, highest)
		}
		t.Logf("各程序最高时：%v", highest)
		return nil
	})
	t.Logf("系统说：\n%s", shell(t, "ls -l /bin/ps; ps -Aceo pid,time,rss,comm | sort -k3 -n -r | head -12"))
}
