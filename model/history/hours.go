// Package history 更长的历史存的统计：机器与网址按整点小时、按天各一份（服务的沿用 apm.HourService）。
// Station 按小时查，主控存下来；几个小时合成一天、几个后端合成一个网址都用这里的规则。
package history

import (
	"encoding/json"
	"fmt"
	"math"
)

// Scheme 取法的版本。取法变了要加一：主控据此重新算 ClickHouse 里还有的那几天；过了保留期的照旧留着，所以字段只加、不改含义
const Scheme = 1

// 分几份，各是独立的查询
const (
	PartMachines      = "machines"       // 各台机器（K8s 的节点与外面的机器）
	PartSites         = "sites"          // 各网址背后的后端：请求数、出错、耗时分布
	PartMachineCounts = "machine_counts" // 每小时一共多少份机器的读数（核对存下的小时还对不对）
	PartSiteCounts    = "site_counts"    // 每小时一共多少份入口的读数
)

// Band 一段时间里的最低、平均、最高；N 是平均由几份读数（几分钟）得出的：几段合起来时按它加权，不把各段的平均再平均。
// 写成 [最低, 平均, 最高, N]：一台机器一小时有十来个，键名比数还长
type Band struct {
	Lo, Avg, Hi float64
	N           int64
}

// MarshalJSON 见 Band
func (b Band) MarshalJSON() ([]byte, error) {
	return json.Marshal([4]float64{b.Lo, b.Avg, b.Hi, float64(b.N)})
}

// UnmarshalJSON 见 Band
func (b *Band) UnmarshalJSON(raw []byte) error {
	var v []float64
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	if len(v) != 4 {
		return fmt.Errorf("最低、平均、最高、份数要四个数，收到 %d 个", len(v))
	}
	*b = Band{Lo: v[0], Avg: v[1], Hi: v[2], N: int64(v[3])}
	return nil
}

// IsZero 一份读数都没有（写成 JSON 时不带）
func (b Band) IsZero() bool { return b.N == 0 }

// Add 并进另一段：最低取更低的、最高取更高的、平均按份数加权
func (b *Band) Add(o Band) {
	switch {
	case o.N <= 0:
	case b.N <= 0:
		*b = o
	default:
		n := b.N + o.N
		*b = Band{Lo: min(b.Lo, o.Lo), Hi: max(b.Hi, o.Hi), Avg: (b.Avg*float64(b.N) + o.Avg*float64(o.N)) / float64(n), N: n}
	}
}

// Rounded 按几位小数存
func (b Band) Rounded(decimals int) Band {
	pow := math.Pow10(decimals)
	round := func(v float64) float64 { return math.Round(v*pow) / pow }
	return Band{Lo: round(b.Lo), Avg: round(b.Avg), Hi: round(b.Hi), N: b.N}
}

// MachineHour 一台机器一小时（或一天）的读数。各项先按分钟平均，再取这一小时的最低、平均、最高；一份读数都没有的不带
type MachineHour struct {
	Hour int64  `json:"t"` // 整点（存的是一天时为那天的 0 点，UTC），Unix 秒
	Node string `json:"node"`
	// CPU / Memory 用了百分之几；Load 一分钟负载；Temp CPU 最热的传感器（摄氏度，按每次读数）
	CPU    Band `json:"cpu,omitzero"`
	Memory Band `json:"mem,omitzero"`
	Load   Band `json:"load,omitzero"`
	Temp   Band `json:"temp,omitzero"`
	// NetRx / NetTx 各网卡（不算 lo）合起来每秒收、发多少字节
	NetRx Band `json:"rx,omitzero"`
	NetTx Band `json:"tx,omitzero"`
	// MemoryBytes 内存一共多大
	MemoryBytes int64       `json:"memb,omitempty"`
	Mounts      []MountHour `json:"mounts,omitempty"`
	Disks       []DiskHour  `json:"disks,omitempty"`
}

// MountHour 一块已挂载的盘的空间：同一个设备挂在几处时只留路径最短的那一处
type MountHour struct {
	Mount  string `json:"at"`
	Device string `json:"dev,omitempty"`
	Bytes  int64  `json:"b"` // 一共多大
	Used   Band   `json:"used"`
}

// DiskHour 一块盘（整盘的设备名）每秒读、写多少字节
type DiskHour struct {
	Device string `json:"dev"`
	Read   Band   `json:"r,omitzero"`
	Write  Band   `json:"w,omitzero"`
	// Primary 主磁盘（与节点详情那条读写曲线同一块）
	Primary bool `json:"main,omitempty"`
}

// SiteHour 一个后端一小时（或一天）从入口收到的请求：都是确切的个数，扣过 AtlHyper 自己的探测
type SiteHour struct {
	Hour    int64  `json:"t"`
	Backend string `json:"svc"` // 服务键，同 slo.IngressSLO.ServiceKey
	// Hosts 那时候哪些域名转到它：域名换了后端，旧的历史还认得出是谁的
	Hosts        []string `json:"hosts,omitempty"`
	Requests     int64    `json:"n"`
	Errors       int64    `json:"e,omitempty"` // 5xx
	ClientErrors int64    `json:"c,omitempty"` // 4xx
	// Latency 耗时分布；入口没给时不带
	Latency *SiteLatency `json:"h,omitempty"`
}

// SiteLatency 入口给的耗时分布：Bounds 各桶的上界（毫秒），Counts 每桶几个，最后多一个是超出最后边界的
type SiteLatency struct {
	Bounds []float64 `json:"le"`
	Counts []uint64  `json:"n"`
}

// HourCount 一小时一共多少份读数
type HourCount struct {
	Hour  int64 `json:"t"`
	Count int64 `json:"n"`
}

// HourStats 一次按小时查询的结果：要了哪几份就带哪几份
type HourStats struct {
	Scheme        int           `json:"scheme"`
	Machines      []MachineHour `json:"machines,omitempty"`
	Sites         []SiteHour    `json:"sites,omitempty"`
	MachineCounts []HourCount   `json:"machineCounts,omitempty"`
	SiteCounts    []HourCount   `json:"siteCounts,omitempty"`
	// Truncated 行数到了上限、后面的没有取到：这份结果不能存
	Truncated bool `json:"truncated,omitempty"`
}
