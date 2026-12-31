package history

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"AtlHyper/model_v3/apm"
)

// 更长的历史一共占多少：5 台机器（各 3 块挂载的盘、2 块整盘）、15 个服务、14 个网址，按小时留 90 天、按天留 1 年，
// 一份、一个时刻一行，内容是压缩过的 JSON。上限 50 MB
func TestSizeOfLongHistory(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	band := func(scale float64, decimals int, n int64) Band {
		avg := scale * (0.2 + 0.3*rng.Float64())
		return Band{Lo: avg * rng.Float64(), Avg: avg, Hi: avg * (1 + 2*rng.Float64()), N: n}.Rounded(decimals)
	}
	machines := func(n int64) HourStats {
		out := HourStats{Scheme: Scheme}
		for i := range 5 {
			m := MachineHour{Hour: 1_790_000_000, Node: fmt.Sprintf("node-%d", i), MemoryBytes: 16 << 30, CPU: band(100, 1, n), Memory: band(100, 1, n), Load: band(8, 2, 4*n),
				Temp: band(90, 1, 4*n), NetRx: band(5e6, 0, n), NetTx: band(5e6, 0, n)}
			for k := range 3 {
				m.Mounts = append(m.Mounts, MountHour{Mount: fmt.Sprintf("/data/%d", k), Device: fmt.Sprintf("/dev/nvme%dn1p1", k), Bytes: 1 << 40, Used: band(100, 1, n)})
			}
			for k := range 2 {
				m.Disks = append(m.Disks, DiskHour{Device: fmt.Sprintf("nvme%dn1", k), Primary: k == 0, Read: band(3e6, 0, n), Write: band(3e6, 0, n)})
			}
			out.Machines = append(out.Machines, m)
		}
		return out
	}
	services := func(requests int) apm.HourStats {
		out := apm.HourStats{Scheme: apm.HourStatsScheme}
		for i := range 15 {
			counts := map[uint16]uint64{}
			for range requests {
				counts[apm.LatencyBucketOf(uint64(2e7*(0.2+rng.ExpFloat64())))]++
			}
			var buckets []uint16
			for b := range counts {
				buckets = append(buckets, b)
			}
			slices.Sort(buckets)
			var each []uint64
			for _, b := range buckets {
				each = append(each, counts[b])
			}
			latency, err := apm.EncodeLatencyCounts(buckets, each)
			if err != nil {
				t.Fatal(err)
			}
			out.Services = append(out.Services, apm.HourService{Hour: 1_790_000_000, Name: fmt.Sprintf("service-%d", i), Namespace: "shop", Environment: "production", Workload: fmt.Sprintf("service-%d", i),
				K8sNamespace: "shop", WorkloadRef: fmt.Sprintf("Deployment/service-%d", i), Pod: fmt.Sprintf("service-%d-%x", i, rng.Uint32()), LatestNs: 1_790_000_000_000_000_000 + rng.Int64N(3.6e12),
				RequestStats: apm.RequestStats{Count: int64(requests), Errors: 3, SumNs: rng.Uint64N(1e12), MinNs: rng.Uint64N(1e6), MaxNs: rng.Uint64N(1e9), Latency: latency}})
		}
		return out
	}
	sites := func(requests uint64) HourStats {
		out := HourStats{Scheme: Scheme}
		bounds := []float64{5, 10, 25, 50, 75, 100, 150, 200, 300, 400, 500, 750, 1000, 1500, 2000, 3000, 5000, 10000}
		for i := range 14 {
			s := SiteHour{Hour: 1_790_000_000, Backend: fmt.Sprintf("shop/service-%d", i), Hosts: []string{fmt.Sprintf("service-%d.example.com", i)}, Requests: int64(requests), Errors: 3, ClientErrors: 9,
				Latency: &SiteLatency{Bounds: bounds, Counts: make([]uint64, len(bounds)+1)}}
			for k := range s.Latency.Counts {
				s.Latency.Counts[k] = rng.Uint64N(1 + requests/uint64(k+1))
			}
			out.Sites = append(out.Sites, s)
		}
		return out
	}
	packed := func(v any) int {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if _, err := zw.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Len()
	}
	const rowOverhead = 120 // 集群、哪一份、时刻、版本、个数、算的时刻，加两处索引
	total := 0
	for _, part := range []struct {
		name      string
		hour, day int
	}{
		{"机器", packed(machines(60)), packed(machines(1440))},
		{"服务", packed(services(500)), packed(services(12000))},
		{"网址", packed(sites(500)), packed(sites(12000))},
	} {
		hours, days := (part.hour+rowOverhead)*24*90, (part.day+rowOverhead)*365
		total += hours + days
		t.Logf("%s：一小时一行 %d 字节，90 天 %.1f MB；一天一行 %d 字节，1 年 %.2f MB", part.name, part.hour, float64(hours)/1e6, part.day, float64(days)/1e6)
	}
	t.Logf("合计 %.1f MB", float64(total)/1e6)
	if total > 50e6 {
		t.Errorf("更长的历史占 %d 字节，上限 50 MB", total)
	}
}
