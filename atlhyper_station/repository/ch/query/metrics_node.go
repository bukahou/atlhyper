// metrics_node.go 一台节点的当前指标：并行跑各项查询，再合成一条。

package query

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"AtlHyper/common/logger"
	"AtlHyper/model_v3/metrics"
)

// =============================================================================
// 节点指标组装
// =============================================================================

// buildNodeMetrics 组装单节点完整指标
func (r *metricsRepository) buildNodeMetrics(ctx context.Context, ip, nodeName string) (*metrics.NodeMetrics, error) {
	nm := &metrics.NodeMetrics{
		NodeName:  nodeName,
		NodeIP:    ip,
		Timestamp: time.Now(),
	}

	// hwmon chip 可读名只有一张小表，先同步查一次，温度 / 硬件 / 画像三处共用
	chipNameByPath := r.queryChipNames(ctx, ip)
	chipNames := make([]string, 0, len(chipNameByPath))
	for _, name := range chipNameByPath {
		chipNames = append(chipNames, name)
	}
	var machine string // uname machine，Wait 后与 chipNames 一起推导画像

	// 并行查询各指标类别。
	//
	// 每路查询失败必须记账到 Unavailable（2026-08-29 压测缺陷 ①：
	// 此前 8/9 路遇错静默 return，零值被前端当真实测量渲染成 0.0%）。
	// 一路内部只要有查询失败，整个 section 保守地标为不可用 ——
	// 「数据不完整，别信」优于「部分是真的但你分不清哪部分」。
	var wg sync.WaitGroup
	var mu sync.Mutex
	var unavailable, pending []string

	markFailed := func(err error, sections ...string) {
		if err == nil {
			return
		}
		mu.Lock()
		unavailable = append(unavailable, sections...)
		mu.Unlock()
	}

	// 靠两次采样算的几类：查到了、但还算不出来的记下，不留着零值当 0
	markRated := func(section string, rated bool, err error) {
		markFailed(err, section)
		if err == nil && !rated {
			mu.Lock()
			pending = append(pending, section)
			mu.Unlock()
		}
	}

	wg.Add(10) // TCP / System 已并入 fillScalarGauges

	// CPU
	go func() {
		defer wg.Done()
		rated, err := r.fillCPU(ctx, ip, nm)
		markRated(metrics.SectionCPU, rated, err)
	}()

	// 标量 gauge：内存 / TCP / 系统资源 / OOM / 欠压 / 开机时间
	// 六类合并为一个查询（见 fillScalarGauges 的注释）
	go func() {
		defer wg.Done()
		markFailed(r.fillScalarGauges(ctx, ip, nm),
			metrics.SectionMemory, metrics.SectionTCP, metrics.SectionSystem)
	}()

	// Disk
	go func() {
		defer wg.Done()
		rated, err := r.fillDisks(ctx, ip, nm)
		markRated(metrics.SectionDisks, rated, err)
	}()

	// Network
	go func() {
		defer wg.Done()
		rated, err := r.fillNetworks(ctx, ip, nm)
		markRated(metrics.SectionNetworks, rated, err)
	}()

	// Temperature
	go func() {
		defer wg.Done()
		markFailed(r.fillTemperature(ctx, ip, nm, chipNameByPath), metrics.SectionTemperature)
	}()

	// Hardware（风扇 / 散热 / 欠压）
	go func() {
		defer wg.Done()
		markFailed(r.fillHardware(ctx, ip, nm), metrics.SectionHardware)
	}()

	// PSI
	go func() {
		defer wg.Done()
		rated, err := r.fillPSI(ctx, ip, nm)
		markRated(metrics.SectionPSI, rated, err)
	}()

	// VMStat + Softnet
	go func() {
		defer wg.Done()
		rated, err := r.fillVMStat(ctx, ip, nm)
		markRated(metrics.SectionVMStat, rated, err)
	}()

	// Uptime + Kernel + machine
	go func() {
		defer wg.Done()
		m, err := r.fillSystemInfo(ctx, ip, nm)
		machine = m
		markFailed(err, metrics.SectionSystemInfo)
	}()

	// 盘的健康、软 RAID、ZFS、内存纠错：没查到的写在它自己的 Reader 里
	go func() {
		defer wg.Done()
		nm.Health = r.hostHealthOf(ctx, ip)
	}()

	wg.Wait()

	nm.HardwareProfile = metrics.DetectHardwareProfile(machine, chipNames)
	ensureNodeMetricsSlices(nm)

	sort.Strings(pending)
	nm.Pending = pending

	// 采集失败显式声明（错误驱动，替代旧的零值启发式 detectMissingParts）。
	// 消费方据此把缺失格渲染为「无数据」而非绿色 0.0%。
	// 排序保证同一失败集合产出确定的列表（并发写入顺序不定）。
	if len(unavailable) > 0 {
		sort.Strings(unavailable)
		nm.Unavailable = unavailable
		logger.Warn("节点指标采集不全",
			"node", nodeName,
			"缺失", strings.Join(unavailable, ","),
			"提示", "多为 ClickHouse 查询被 context 取消，检查 system.query_log 里的 Broken pipe")
	}

	// 部分失败不是致命错误：节点必须带着 Unavailable 返回，
	// 返回 error 会让调用方丢弃整个节点（比缺几格更糟）。
	return nm, nil
}

// detectMissingParts 找出没采到的部件。
//
// 只检测「每个节点都该有」的四项：温度传感器、风扇、盘温这些本来就因机型而异
// （raspi4 没有盘温、desk 没有风扇转速），报出来是噪声不是信号。
//
// 检测结果而不是包装每一处查询错误：零侵入，且更贴近用户实际看到的现象。
// ensureNodeMetricsSlices 把 nil 切片补成空切片。
//
// 前端类型声明的是数组（disks: NodeDisk[]），而 Go 的 nil 切片会序列化成 null 而不是 []，
// 于是 n.disks.find(...) 直接抛 TypeError，整页白屏 ——
// 2026-08-24 线上就是这么崩的：两个节点的 fill* 全部没拿到数据（ClickHouse 查询超时），
// 其余五个节点正常，页面却整个挂掉。
//
// 单个查询失败只该让那一格显示「无数据」，不该炸掉整个页面。
// 这是后端的责任：契约说是数组，就必须给数组。
func ensureNodeMetricsSlices(nm *metrics.NodeMetrics) {
	if nm.Disks == nil {
		nm.Disks = []metrics.NodeDisk{}
	}
	if nm.Networks == nil {
		nm.Networks = []metrics.NodeNetwork{}
	}
	if nm.Temperature.Sensors == nil {
		nm.Temperature.Sensors = []metrics.TempSensor{}
	}
	if nm.CPU.FreqHz == nil {
		nm.CPU.FreqHz = []float64{}
	}
	if nm.Hardware != nil {
		if nm.Hardware.Fans == nil {
			nm.Hardware.Fans = []metrics.FanSensor{}
		}
		if nm.Hardware.Cooling == nil {
			nm.Hardware.Cooling = []metrics.CoolingDevice{}
		}
	}
}
