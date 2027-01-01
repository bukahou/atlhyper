package model

import "AtlHyper/model_v3/metrics"

// NodeGauges 一台机器现在怎样：详情最上面那一排仪表，K8s 节点与不在 K8s 里的机器同一套
type NodeGauges struct {
	Items []NodeGauge `json:"items"`
	// Absent 这台机器上取不到的几样，各写为什么
	Absent []NodeGaugeAbsent `json:"absent"`
}

// NodeGaugeKey 一个仪表量的是什么（也是先后）
type NodeGaugeKey string

const (
	GaugeCPU     NodeGaugeKey = "cpu"
	GaugeMemory  NodeGaugeKey = "memory"
	GaugeDisk    NodeGaugeKey = "disk"    // 系统盘（主磁盘）；别的盘看 NodeMetricsView.Volumes
	GaugeDiskIO  NodeGaugeKey = "diskIO"  // 主磁盘的读写
	GaugeNetwork NodeGaugeKey = "network" // 在用网卡的收发
	GaugeTemp    NodeGaugeKey = "temp"    // CPU 最热的一个传感器
)

// NodeGauge 一个仪表
type NodeGauge struct {
	Key NodeGaugeKey `json:"key"`
	// Value cpu / memory / disk 是百分比，temp 是 °C，diskIO 是读 + 写、network 是收 + 发（字节 / 秒）
	Value float64 `json:"value"`
	// Fill 画到几成（0–100）：百分比的就是它自己，temp 是离危险线还有多远，diskIO 是盘忙着的时间，network 是占网卡速率；说不出为 null
	Fill *float64 `json:"fill"`
	Tone Tone     `json:"tone"`
	// Of 一共多少：cpu 是核数，memory / disk 是字节，network 是网卡速率（字节 / 秒），temp 是危险线（°C）；不知道、没有这一说的为 0
	Of float64 `json:"of"`
	// Free 还剩多少字节（memory / disk），其余为 0
	Free int64 `json:"free"`
	// Mount 是哪块盘（挂载点），只有 disk 有
	Mount string `json:"mount"`
	// Usual 与平时比；没有学过这一项为 null
	Usual *NodeUsual `json:"usual"`
}

// UsualAgainst 现在的值与平时比
type UsualAgainst string

const (
	UsualLearning UsualAgainst = "learning" // 还在学平时的样子
	UsualSame     UsualAgainst = "same"     // 在平时的范围里
	UsualHigher   UsualAgainst = "higher"
	UsualLower    UsualAgainst = "lower"
)

// NodeUsual 与平时比：范围与判异常的同一个
type NodeUsual struct {
	Against UsualAgainst `json:"against"`
	// Value 平时是多少；Delta 现在比它高（正）、低（负）多少
	Value      float64 `json:"value"`
	Delta      float64 `json:"delta"`
	Samples    int64   `json:"samples"`
	LearnAfter int     `json:"learnAfter"`
}

// GaugeAbsentReason 一个仪表为什么没有
type GaugeAbsentReason string

const (
	GaugeAbsentPending     GaugeAbsentReason = "pending"     // 刚接上，要两次采样才算得出
	GaugeAbsentUnavailable GaugeAbsentReason = "unavailable" // 这台机器没有给
	GaugeAbsentLVM         GaugeAbsentReason = "lvm_volume"  // 系统盘是 LVM 等 device-mapper 卷，读写计数对不上这块盘
	GaugeAbsentRoot        GaugeAbsentReason = "root_device" // 系统盘只写着 /dev/root，认不出是哪块盘
)

// NodeGaugeAbsent 取不到的一样
type NodeGaugeAbsent struct {
	Key    NodeGaugeKey      `json:"key"`
	Reason GaugeAbsentReason `json:"reason"`
}

// DiskIOUnavailableOf 这块盘的读写取不到的原因；取得到为空
func DiskIOUnavailableOf(d *metrics.NodeDisk) GaugeAbsentReason {
	switch {
	case d.DeviceMapperVolume():
		return GaugeAbsentLVM
	case d.IOUnknown:
		return GaugeAbsentRoot
	case !d.IOReadable():
		return GaugeAbsentUnavailable
	}
	return ""
}
