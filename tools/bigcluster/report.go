package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"AtlHyper/tools/bigcluster/kubeapi"
)

// profileSeconds CPU 剖析抓多久
const profileSeconds = 30

func (r *runner) measureAndReport(w io.Writer) error {
	var items, js, pb int
	kinds := r.api.Kinds()
	for _, k := range kinds {
		items, js, pb = items+k.Items, js+k.JSONBytes, pb+k.ProtoBytes
	}
	fmt.Fprintf(w, "## %d 节点 %d Pod，%d 个服务在报链路\n\n对象 %d 个，JSON %s，protobuf %s\n\n| 对象 | 个数 | JSON | 一个平均 |\n|---|---|---|---|\n", r.size.Nodes, r.world.PodCount(), r.traced, items, mb(js), mb(pb))
	for _, k := range kinds[:8] {
		fmt.Fprintf(w, "| %s | %d | %s | %.1f KB |\n", k.Path[strings.LastIndexByte(k.Path, '/')+1:], k.Items, mb(k.JSONBytes), float64(k.JSONBytes)/float64(k.Items)/1024)
	}
	if err := r.sleep(r.warmup); err != nil {
		return err
	}
	warmPeak, _ := r.agentProc.takeMemory()
	warmPeakMaster, _ := r.master.takeMemory()
	first := r.relay.take()
	r.api.TakeCalls()
	before, dbBefore := r.processed(), r.databaseBytes()
	agentCPU, masterCPU, began := r.agentProc.cpuTime(), r.master.cpuTime(), time.Now()

	profiled := make(chan error, 2)
	go func() {
		profiled <- r.save(r.agentDebug, fmt.Sprintf("profile?seconds=%d", profileSeconds), "agent-cpu.pprof")
	}()
	go func() {
		profiled <- r.save(r.masterDebug, fmt.Sprintf("profile?seconds=%d", profileSeconds), "master-cpu.pprof")
	}()
	if err := r.sleep(r.measure); err != nil {
		return err
	}
	for range 2 {
		if err := <-profiled; err != nil {
			fmt.Fprintf(w, "剖析没抓到：%v\n", err)
		}
	}
	took := time.Since(began)
	agentCPU, masterCPU = r.agentProc.cpuTime()-agentCPU, r.master.cpuTime()-masterCPU
	agentPeak, agentAverage := r.agentProc.takeMemory()
	masterPeak, masterAverage := r.master.takeMemory()
	pushes, after := r.relay.take(), r.processed()
	calls, missing := r.api.TakeCalls()
	dbGrowth := r.databaseBytes() - dbBefore
	for _, p := range []struct{ base, name, file string }{{r.agentDebug, "allocs", "agent-allocs.pprof"}, {r.masterDebug, "allocs", "master-allocs.pprof"}, {r.masterDebug, "heap?gc=1", "master-heap.pprof"}, {r.agentDebug, "heap?gc=1", "agent-heap.pprof"}} {
		if err := r.save(p.base, p.name, p.file); err != nil {
			fmt.Fprintf(w, "剖析没抓到：%v\n", err)
		}
	}

	fmt.Fprintf(w, "\n量了 %s（之前先跑 %s，其间推了 %d 份）\n\n", took.Round(time.Second), r.warmup, len(first))
	fmt.Fprintf(w, "| 项 | 中位数 | 最大 |\n|---|---|---|\n")
	row := func(name string, value func(push) float64, unit string) {
		mid, top := spread(pushes, value)
		fmt.Fprintf(w, "| %s | %.2f %s | %.2f %s |\n", name, mid, unit, top, unit)
	}
	row("Agent 列完全部资源", func(p push) float64 { return p.Listing.Seconds() }, "秒")
	row("Agent 从开始列到推到", func(p push) float64 { return p.Collect.Seconds() }, "秒")
	row("快照压缩前", func(p push) float64 { return float64(p.PlainBytes) / (1 << 20) }, "MB")
	row("快照压缩后", func(p push) float64 { return float64(p.WireBytes) / (1 << 20) }, "MB")
	row("接上去的遥测", func(p push) float64 { return float64(p.AddedBytes) / (1 << 20) }, "MB")
	row("主控收下（解压、解码、排上）", func(p push) float64 { return p.Accept.Seconds() }, "秒")
	if n := after.Count - before.Count; n > 0 {
		fmt.Fprintf(w, "| 主控处理一份（平均 / 启动以来最久） | %.2f 秒 | %.2f 秒 |\n", (after.Seconds-before.Seconds)/float64(n), after.MaxSeconds)
	}
	fmt.Fprintf(w, "\n推了 %d 份（隔 %s），主控处理了 %d 份，没轮到就换掉 %d 份\n\n", len(pushes), gaps(pushes), after.Count-before.Count, after.Superseded-before.Superseded)
	fmt.Fprintf(w, "| 进程 | 内存平均 | 内存峰值 | 启动阶段峰值 | CPU（几个核） |\n|---|---|---|---|---|\n")
	fmt.Fprintf(w, "| Agent | %s | %s | %s | %.2f |\n", mb(agentAverage), mb(agentPeak), mb(warmPeak), agentCPU.Seconds()/took.Seconds())
	fmt.Fprintf(w, "| 主控 | %s | %s | %s | %.2f |\n\n库文件涨了 %s（现在 %s）\n", mb(masterAverage), mb(masterPeak), mb(warmPeakMaster), masterCPU.Seconds()/took.Seconds(), mb(dbGrowth), mb(r.databaseBytes()))
	writeCalls(w, calls, missing)
	if r.pages {
		if err := r.writePages(w); err != nil {
			return err
		}
	}
	return r.sleep(time.Second) // 量完那一刻才被杀的也要报出来：上面的数是完整的，看不出这一档其实没撑住
}

// sleep 等一段时间；两个子进程有一个退出了就提前返回
func (r *runner) sleep(d time.Duration) error {
	for deadline := time.Now().Add(d); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		for _, c := range []*child{r.agentProc, r.master} {
			if err := c.exited(); err != nil {
				return err
			}
		}
		if free := availableMB(); free < minFreeMB/3 {
			return fmt.Errorf("可用内存只剩 %d MiB，停下", free)
		}
	}
	return nil
}

func writeCalls(w io.Writer, calls []kubeapi.Calls, missing map[string]int) {
	count, rounds := 0, 1
	var plain, wire int64
	var server time.Duration
	for _, c := range calls {
		count, plain, wire, server = count+c.Count, plain+c.PlainBytes, wire+c.WireBytes, server+c.ServerTime
		if c.Path == "/api/v1/pods" {
			rounds = c.Count // Pod 列表每轮正好一次
		}
	}
	n := float64(rounds)
	fmt.Fprintf(w, "\n每轮 %.1f 个请求（另有 %d 个地址不存在），%s，压缩后 %s，接口一侧用时合计 %.2f 秒\n\n| 列表 | 每轮几次 | 每轮多大 | 压缩后 | 一次多久 |\n|---|---|---|---|---|\n", float64(count)/n, len(missing), mb(int(float64(plain)/n)), mb(int(float64(wire)/n)), server.Seconds()/n)
	for _, c := range calls[:min(8, len(calls))] {
		fmt.Fprintf(w, "| %s | %.1f | %s | %s | %.2f 秒 |\n", c.Path, float64(c.Count)/n, mb(int(float64(c.PlainBytes)/n)), mb(int(float64(c.WireBytes)/n)), c.ServerTime.Seconds()/float64(c.Count))
	}
	fmt.Fprintf(w, "\n不存在的地址：%v\n", missing)
}

func (r *runner) writePages(w io.Writer) error {
	client, err := login(r.masterWeb, clusterID, "admin", placeholder)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "\n| 页面接口 | 状态 | 中位数 | 最久 | 回多大 |\n|---|---|---|---|---|\n")
	for _, p := range pagesOf(r.world) {
		got, err := client.measure(p, 5)
		if err != nil {
			fmt.Fprintf(w, "| %s | 没答：%v | | | |\n", p.name, err)
			continue
		}
		fmt.Fprintf(w, "| %s | %d | %d 毫秒 | %d 毫秒 | %s |\n", p.name, got.Status, got.Median.Milliseconds(), got.Max.Milliseconds(), mb(got.Bytes))
	}
	return nil
}

func (r *runner) processed() (out processing) {
	resp, err := http.Get(r.masterDebug + "/processing")
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out
}

func (r *runner) save(base, name, file string) error {
	resp, err := http.Get(base + "/debug/pprof/" + name)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	out, err := os.Create(filepath.Join(r.outDir, file))
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, resp.Body)
	return err
}

// databaseBytes 库所在目录的全部文件（库、预写日志、复发日志库）
func (r *runner) databaseBytes() (total int64) {
	files, _ := os.ReadDir(filepath.Dir(r.databasePath))
	for _, f := range files {
		if info, err := f.Info(); err == nil {
			total += info.Size()
		}
	}
	return total
}

func spread(pushes []push, value func(push) float64) (mid, top float64) {
	if len(pushes) == 0 {
		return 0, 0
	}
	all := make([]float64, len(pushes))
	for i, p := range pushes {
		all[i] = value(p)
	}
	slices.Sort(all)
	return all[len(all)/2], all[len(all)-1]
}

func gaps(pushes []push) string {
	if len(pushes) < 2 {
		return "—"
	}
	return (pushes[len(pushes)-1].At.Sub(pushes[0].At) / time.Duration(len(pushes)-1)).Round(100 * time.Millisecond).String()
}

func mb[T int | int64](n T) string { return fmt.Sprintf("%.1f MB", float64(n)/(1<<20)) }

// availableMB 本机还有多少可用内存
func availableMB() int {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(raw)) {
		var kb int
		if n, _ := fmt.Sscanf(line, "MemAvailable: %d kB", &kb); n == 1 {
			return kb >> 10
		}
	}
	return 0
}
