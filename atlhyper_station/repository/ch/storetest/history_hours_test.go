//go:build realstore

package storetest

import (
	"context"
	"math"
	"testing"
	"time"

	historyquery "AtlHyper/atlhyper_station/repository/ch/query/history"
	nodequery "AtlHyper/atlhyper_station/repository/ch/query/node"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/command"
	"AtlHyper/model/history"
	"AtlHyper/model/metrics"
)

// checkHistoryHours 按小时存的与页面上现查的是同一回事：各网址各小时相加等于打进去的，各台机器的平均等于节点历史那条曲线的平均
func checkHistoryHours(t *testing.T, client sdk.ClickHouseClient, now time.Time) {
	t.Helper()
	ctx := context.Background()
	repo := historyquery.NewHistoryHoursRepository(client, nodes(), traefikBackends{})
	requests, errors, inBuckets := map[string]int64{}, map[string]int64{}, map[string]uint64{}
	first := now.UTC().Truncate(time.Hour).Add(-time.Hour)
	for hour := first; hour.Before(now); hour = hour.Add(time.Hour) { // 一小时一条：每小时头一份的增量要靠往前多看的那一截
		points, err := repo.SiteHours(ctx, command.HourRange{From: hour, To: hour.Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range points {
			if !p.Timestamp.Equal(hour) {
				t.Errorf("要 %s 这一小时，给了 %s 的", hour, p.Timestamp)
			}
			requests[p.ServiceKey] += p.TotalRequests
			errors[p.ServiceKey] += p.TotalErrors
			for _, n := range history.SiteLatencyOf(p.LatencyBuckets).Counts {
				inBuckets[p.ServiceKey] += n
			}
		}
	}
	for key, want := range ingressWant {
		if requests[key] != want.requests || errors[key] != want.errors || inBuckets[key] != uint64(want.requests) {
			t.Errorf("%s：各小时相加 %d、失败 %d、耗时分布里 %d，要 %d、%d、%d", key, requests[key], errors[key], inBuckets[key], want.requests, want.errors, want.requests)
		}
	}

	rng := command.HourRange{From: first, To: first.Add(2 * time.Hour)}
	hours, cut, err := repo.MachineHours(ctx, rng, true)
	if err != nil || cut {
		t.Fatalf("各台机器按小时的统计：%v，行数到了上限 = %v", err, cut)
	}
	curves, err := nodequery.NewMetricsQueryRepository(client, nodes()).GetNodeMetricsHistory(ctx, nodeName, rng.From, rng.To)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, h := range hours {
		if h.Node != nodeName {
			continue
		}
		seen++
		var root, read, write history.Band
		for _, m := range h.Mounts {
			if m.Mount == "/" {
				root = m.Used
			}
		}
		for _, d := range h.Disks {
			if d.Primary {
				read, write = d.Read, d.Write
			}
		}
		for key, got := range map[string]history.Band{"cpu": h.CPU, "memory": h.Memory, "temp": h.Temp, "netRx": h.NetRx, "netTx": h.NetTx, "disk": root, "diskRead": read, "diskWrite": write} {
			want, n := averageIn(curves[key], h.Hour)
			if n == 0 && got.IsZero() {
				continue
			}
			if (n == 0) != got.IsZero() || math.Abs(got.Avg-want) > max(1, want*0.02) || got.Lo > got.Avg+0.1 || got.Hi < got.Avg-0.1 {
				t.Errorf("%s 在 %s：存的是 %+v，节点历史这一小时的平均是 %.2f（%d 格）", key, time.Unix(h.Hour, 0).UTC(), got, want, n)
			}
		}
	}
	if seen == 0 {
		t.Errorf("没有 %s 的：%+v", nodeName, hours)
	}
	counts, err := repo.MachineCounts(ctx, rng)
	if err != nil || len(counts) == 0 {
		t.Errorf("各小时收到几份：%+v，%v", counts, err)
	}
}

func averageIn(points []metrics.Point, hour int64) (avg float64, n int) {
	for _, p := range points {
		if at := p.Timestamp.Unix(); at >= hour && at < hour+3600 {
			avg, n = avg+p.Value, n+1
		}
	}
	return avg / float64(max(n, 1)), n
}
