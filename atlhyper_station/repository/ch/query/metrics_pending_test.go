package query

import (
	"context"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/metrics"
)

// oneSample 每个指标只有一次采样的一台节点：瞬时值查得到，要两次采样才算得出的（max(TimeUnix) > min(TimeUnix)）一行都没有。
// two 为真时已经有两次了：CPU 空闲八成，盘在写、网卡在收、压力与缺页都是真的 0
type oneSample struct {
	querytest.CannedRows
	two bool
}

type noRow struct{}

func (noRow) Scan(...any) error { return nil }

func (c *oneSample) QueryRow(context.Context, string, ...any) sdk.Row { return noRow{} }

func (c *oneSample) Query(_ context.Context, q string, _ ...any) (sdk.Rows, error) {
	switch {
	case strings.Contains(q, "node_load1") && !strings.Contains(q, "count()"):
		return &querytest.RowSet{Rows: [][]any{{"node_load1", 1.5}}}, nil
	case !strings.Contains(q, "HAVING max(TimeUnix) > min(TimeUnix)") || !c.two:
		return &querytest.RowSet{}, nil
	case strings.Contains(q, "node_cpu_seconds_total"):
		return &querytest.RowSet{Rows: [][]any{{"idle", 0.8}, {"user", 0.2}}}, nil
	case strings.Contains(q, "node_disk_read_bytes_total"):
		return &querytest.RowSet{Rows: [][]any{{"sda", "node_disk_written_bytes_total", 4096.0}}}, nil
	case strings.Contains(q, "node_network_receive_bytes_total"):
		return &querytest.RowSet{Rows: [][]any{{"eth0", "node_network_receive_bytes_total", 100.0}}}, nil
	case strings.Contains(q, "node_pressure_cpu"):
		return &querytest.RowSet{Rows: [][]any{{"node_pressure_cpu_waiting_seconds_total", 0.0}}}, nil
	case strings.Contains(q, "node_vmstat_pgfault"):
		return &querytest.RowSet{Rows: [][]any{{"node_vmstat_pgfault", 0.0}}}, nil
	}
	return &querytest.RowSet{}, nil
}

// 刚装好的头一分钟每样只采了一次，速率算不出来：说还没有数，不是 0%，也不是没采到；同一类里不靠两次采样的照常给。
// 有两次之后就是真的数，0 就是 0
func TestBuildNodeMetrics_OneSampleIsPending(t *testing.T) {
	rates := []string{metrics.SectionCPU, metrics.SectionDisks, metrics.SectionNetworks, metrics.SectionPSI, metrics.SectionVMStat}
	slices.Sort(rates)

	r := &metricsRepository{client: &oneSample{}}
	nm, err := r.buildNodeMetrics(t.Context(), "node-1", "node-1")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(nm.Pending, rates) {
		t.Errorf("还没有数的是 %v，要 %v", nm.Pending, rates)
	}
	if len(nm.Unavailable) != 0 {
		t.Errorf("查到了的不算没采到：%v", nm.Unavailable)
	}
	if nm.CPU.Load1 != 1.5 {
		t.Errorf("负载是瞬时值，照常给：%v", nm.CPU.Load1)
	}
	for _, section := range rates {
		if nm.HasRates(section) {
			t.Errorf("%s 还算不出来", section)
		}
	}

	r = &metricsRepository{client: &oneSample{two: true}}
	if nm, err = r.buildNodeMetrics(t.Context(), "node-1", "node-1"); err != nil {
		t.Fatal(err)
	}
	if len(nm.Pending) != 0 || !nm.HasRates(metrics.SectionCPU) || nm.CPU.UsagePct != 20 || nm.Disks[0].WriteBytesPerSec != 4096 || nm.Networks[0].RxBytesPerSec != 100 {
		t.Errorf("有两次采样之后就有数：%v %+v", nm.Pending, nm)
	}
}

// 查询失败的写没采到，不另写还没有数
func TestBuildNodeMetrics_FailedIsNotPending(t *testing.T) {
	nm, _ := (&metricsRepository{client: newFailingCHClient(t)}).buildNodeMetrics(t.Context(), "node-1", "node-1")
	if len(nm.Pending) != 0 || nm.HasRates(metrics.SectionCPU) {
		t.Errorf("查询失败：%v", nm.Pending)
	}
}
