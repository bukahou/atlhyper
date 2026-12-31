package history

import (
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"AtlHyper/model_v3/apm"
)

const testDay = 1_790_035_200 // 某天 0 点（UTC）

// 一台机器的一天：最低最高取各小时里的、平均按份数加权；中途换的盘、换的主磁盘、加的内存取最近的，算不上的项不出现
func TestMachinesOfDay(t *testing.T) {
	band := func(lo, avg, hi float64, n int64) Band { return Band{Lo: lo, Avg: avg, Hi: hi, N: n} }
	got := MachinesOfDay(testDay, []MachineHour{
		{Hour: testDay, Node: "node-2", CPU: band(5, 6, 7, 60)},
		{Hour: testDay, Node: "node-1", CPU: band(10, 20, 30, 60), Load: band(0.1, 0.25, 1, 60), MemoryBytes: 8, NetRx: band(1, 2, 3, 60),
			Mounts: []MountHour{{Mount: "/", Device: "/dev/sda1", Bytes: 100, Used: band(40, 41, 42, 60)}},
			Disks:  []DiskHour{{Device: "sda", Read: band(0, 10, 20, 60), Primary: true}}},
		{Hour: testDay + 3600, Node: "node-1", CPU: band(2, 50, 99, 20), MemoryBytes: 16, NetRx: band(0, 9, 90, 30),
			Mounts: []MountHour{{Mount: "/", Device: "/dev/nvme0n1p1", Bytes: 200, Used: band(20, 21, 22, 60)}, {Mount: "/data", Bytes: 5, Used: band(1, 1, 1, 60)}},
			Disks:  []DiskHour{{Device: "nvme0n1", Read: band(1, 1, 1, 60), Primary: true}, {Device: "sda", Read: band(5, 40, 80, 60)}}},
	})
	want := []MachineHour{
		{Hour: testDay, Node: "node-1", CPU: band(2, 27.5, 99, 80), Load: band(0.1, 0.25, 1, 60), MemoryBytes: 16, NetRx: band(0, 4, 90, 90),
			Mounts: []MountHour{{Mount: "/", Device: "/dev/nvme0n1p1", Bytes: 200, Used: band(20, 31, 42, 120)}, {Mount: "/data", Bytes: 5, Used: band(1, 1, 1, 60)}},
			Disks:  []DiskHour{{Device: "sda", Read: band(0, 25, 80, 120)}, {Device: "nvme0n1", Read: band(1, 1, 1, 60), Primary: true}}},
		{Hour: testDay, Node: "node-2", CPU: band(5, 6, 7, 60)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("合出来：\n%+v\n应为：\n%+v", got, want)
	}
}

// 一个网址的一天：个数与分布相加，域名取并集
func TestSitesOfDay(t *testing.T) {
	latency := func(counts ...uint64) *SiteLatency { return &SiteLatency{Bounds: []float64{100, 500}, Counts: counts} }
	hours := []SiteHour{
		{Hour: testDay, Backend: "shop/web", Hosts: []string{"b.example.com"}, Requests: 10, Errors: 1, Latency: latency(9, 1, 0)},
		{Hour: testDay, Backend: "shop/api", Requests: 5},
		{Hour: testDay + 3600, Backend: "shop/web", Hosts: []string{"a.example.com", "b.example.com"}, Requests: 20, ClientErrors: 2, Latency: latency(10, 5, 5)},
	}
	got := SitesOfDay(testDay, hours)
	want := []SiteHour{{Hour: testDay, Backend: "shop/api", Requests: 5},
		{Hour: testDay, Backend: "shop/web", Hosts: []string{"a.example.com", "b.example.com"}, Requests: 30, Errors: 1, ClientErrors: 2, Latency: latency(19, 6, 5)}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("合出来 %+v", got)
	}
	if hours[0].Requests != 10 || hours[0].Latency.Counts[0] != 9 {
		t.Error("原来的小时被改了")
	}
}

// 一个服务的一天：与把每个请求放在一起算的一样（分位数差不超过一格）；没有请求的小时算进最低；最慢的一小时认得出来
func TestServicesOfDay(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	hourOf := func(hour int64, name string, n int, scale, weight float64) (apm.HourService, []uint64) {
		counts, each := map[uint16]uint64{}, make([]uint64, 0, n)
		h := apm.HourService{Hour: hour, Name: name, Namespace: "shop", Pod: name + "-pod", LatestNs: hour * 1e9}
		h.MinNs = math.MaxUint64
		for range n {
			ns := uint64(scale * 1e6 * (0.2 + rng.ExpFloat64()))
			each = append(each, ns)
			counts[apm.LatencyBucketOf(ns)]++
			h.Count, h.SumNs, h.MinNs, h.MaxNs = h.Count+1, h.SumNs+ns, min(h.MinNs, ns), max(h.MaxNs, ns)
		}
		h.Errors = 2
		if weight > 1 {
			h.Estimated = weight * float64(n)
		}
		buckets := make([]uint16, 0, len(counts))
		for b := range counts {
			buckets = append(buckets, b)
		}
		slices.Sort(buckets)
		var sizes []uint64
		for _, b := range buckets {
			sizes = append(sizes, counts[b])
		}
		var err error
		if h.Latency, err = apm.EncodeLatencyCounts(buckets, sizes); err != nil {
			t.Fatal(err)
		}
		return h, each
	}
	a1, ns1 := hourOf(testDay, "web", 300, 10, 1)
	a2, ns2 := hourOf(testDay+3600, "web", 40, 900, 1)
	a3, ns3 := hourOf(testDay+7200, "web", 900, 12, 1)
	b2, _ := hourOf(testDay+3600, "api", 50, 10, 4)
	got, err := ServicesOfDay(testDay, [][]apm.HourService{{a1}, {b2, a2}, {a3}})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	api, web := got[0], got[1]
	if api.Name != "api" || api.FewestRequests != 0 || api.MostRequests != 200 || api.Estimated != 200 || api.Count != 50 {
		t.Errorf("只有一小时有请求、采样了的：%+v", api)
	}
	all := slices.Concat(ns1, ns2, ns3)
	slices.Sort(all)
	if web.Hour != testDay || web.Count != 1240 || web.Errors != 6 || web.FewestRequests != 40 || web.MostRequests != 900 || web.Estimated != 0 ||
		web.MinNs != all[0] || web.MaxNs != all[len(all)-1] || web.LatestNs != a3.LatestNs || web.Pod != "web-pod" {
		t.Errorf("合出来：%+v", web)
	}
	if web.SlowestHour != testDay+3600 || web.SlowestRequests != 40 || web.SlowestP95Ms < 900 {
		t.Errorf("最慢的一小时：%d %.0f ms %d 个", web.SlowestHour, web.SlowestP95Ms, web.SlowestRequests)
	}
	var merged apm.LatencyCounts
	if err := merged.Add(web.Latency, web.MinNs, web.MaxNs); err != nil || merged.Total() != 1240 {
		t.Fatalf("%v，分布里 %d 个", err, merged.Total())
	}
	for _, q := range []float64{0.5, 0.95, 0.99} {
		want := float64(all[int(q*float64(len(all)-1))]) / 1e6
		if ms := merged.QuantileMs(q); math.Abs(ms-want)/want > 0.03 {
			t.Errorf("P%.0f = %.2f ms，应为 %.2f", 100*q, ms, want)
		}
	}
}
