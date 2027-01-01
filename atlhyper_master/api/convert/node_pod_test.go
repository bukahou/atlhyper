package convert

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

func TestNodePodRow_OneUnitPerColumn(t *testing.T) {
	pod := func(cpu, mem string, limits map[string]string) *cluster.Pod {
		return &cluster.Pod{
			Summary:    cluster.PodSummary{Name: "p", Namespace: "ns"},
			Status:     cluster.PodStatus{Phase: "Running", CPUUsage: cpu, MemoryUsage: mem},
			Containers: []cluster.PodContainerDetail{{Name: "c", Limits: limits}},
		}
	}
	cases := []struct {
		name             string
		pod              *cluster.Pod
		cpuText, memText string
		cpuPct, memPct   *float64
	}{
		{"有上限", pod("40m", "100Mi", map[string]string{"cpu": "1", "memory": "200Mi"}), "40m", "100 MiB", f64(4), f64(50)},
		{"超过一核也写毫核", pod("1500000000n", "2Gi", nil), "1500m", "2 GiB", nil, nil},
		{"读数是 0", pod("0", "0", map[string]string{"cpu": "500m", "memory": "20Mi"}), "0m", "0 B", f64(0), f64(0)},
		{"没有读数", pod("", "", map[string]string{"cpu": "500m", "memory": "20Mi"}), "", "", nil, nil},
	}
	for _, c := range cases {
		row := NodePodRow(c.pod, nil)
		if row.CPU.Text != c.cpuText || row.Memory.Text != c.memText {
			t.Errorf("%s：用量 %q / %q，要 %q / %q", c.name, row.CPU.Text, row.Memory.Text, c.cpuText, c.memText)
		}
		if !samePct(row.CPU.LimitPct, c.cpuPct) || !samePct(row.Memory.LimitPct, c.memPct) {
			t.Errorf("%s：占上限 %v / %v", c.name, row.CPU.LimitPct, row.Memory.LimitPct)
		}
	}
}

func f64(v float64) *float64 { return &v }

func samePct(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
