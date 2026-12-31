package diskhealth

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"AtlHyper/atlhyper_agent/nodemetrics/readset"
)

// Report 读一遍写下的
type Report struct {
	At    time.Time `json:"at"`
	Disks []Disk    `json:"disks"`
}

// Disk 一块盘。⛔ 没有序列号与 WWN
type Disk struct {
	Device string `json:"device"` // 内核给的名字：sda、nvme0n1，与读写、空间的指标里同一个
	Model  string `json:"model,omitempty"`
	Kind   Kind   `json:"kind"`
	Bytes  uint64 `json:"bytes"`

	Unread Reason  `json:"unread,omitempty"` // 读不到的是为什么
	Asleep bool    `json:"asleep,omitempty"` // 这一次没有问它：在睡，或者从上一次读以后没有人用过
	Health *Health `json:"health,omitempty"`

	ReadAt time.Time `json:"readAt,omitzero"` // Health 是什么时候读的
	Used   string    `json:"used,omitempty"`  // 读的那一次，内核记着它被读写过多少次
}

type Kind string

const (
	HDD  Kind = "hdd"
	SSD  Kind = "ssd" // 不会转的，NVMe 不在内
	NVMe Kind = "nvme"
)

// Reason 为什么读不到
type Reason string

const (
	OverUSB      Reason = "usb"         // 接在 USB 上：有的盒子收到不认得的命令会断线，不去试
	OverNetwork  Reason = "network"     // 走网络的 NVMe，盘不在这台机器上
	NotSupported Reason = "unsupported" // 不是 SATA、NVMe：虚拟机的盘、SAS、存储卡
	SMARTOff     Reason = "smart_off"   // 盘上的 SMART 关着；打开是改设置，不替人改
	Refused      Reason = "refused"     // 问了，不答或答得不全
	NoAnswer     Reason = "no_answer"   // 等了很久没有回来
	Unsure       Reason = "power_unknown"
	NeverAwake   Reason = "asleep" // 从装上起一直在睡，还没有读到过
)

// Health 盘自己记着的。没有给的为 nil
type Health struct {
	Failing []Failure `json:"failing,omitempty"` // 盘自己说要坏了，或已经不能好好用

	EnduranceUsed *float64 `json:"enduranceUsed,omitempty"` // 寿命用掉多少，1 = 厂家说的用完了；会超过 1
	BytesWritten  *uint64  `json:"bytesWritten,omitempty"`
	BytesRead     *uint64  `json:"bytesRead,omitempty"`
	PowerOnHours  *uint64  `json:"powerOnHours,omitempty"`
	Celsius       *float64 `json:"celsius,omitempty"`

	SpareLeft  *float64 `json:"spareLeft,omitempty"`  // 备用块还剩多少
	SpareLimit *float64 `json:"spareLimit,omitempty"` // 低于多少盘自己就报警

	Reallocated   *uint64 `json:"reallocated,omitempty"`   // 换掉了的扇区
	Pending       *uint64 `json:"pending,omitempty"`       // 读不出、等着换的扇区
	Uncorrectable *uint64 `json:"uncorrectable,omitempty"` // 救不回来的：机械盘是扇区数，NVMe 是出过几次
}

// Failure 盘自己说坏在哪
type Failure string

const (
	BelowThreshold Failure = "below_threshold" // 有一项属性低过厂家定的线
	SpareLow       Failure = "spare_low"       // 备用块不够了
	Unreliable     Failure = "unreliable"      // 出错太多，存的东西靠不住
	ReadOnly       Failure = "read_only"       // 已经只读
)

// Places 东西在哪。都写死，不由外面给
type Places struct {
	Dev, Sys string
	Report   string
}

var (
	// OnMachine 外面的机器上：安装脚本写的那个服务
	OnMachine = Places{Dev: "/dev", Sys: "/sys", Report: readset.MachineDisks}
	// OnNode 集群的节点上：容器里的 /dev 只有建容器那一刻有的盘，所以另挂一份
	OnNode = Places{Dev: "/host/dev", Sys: "/sys", Report: readset.NodeDisks}
)

// Every 多久读一遍
const Every = time.Hour

const maxReportBytes = 1 << 20

// ReadReport 读上一次写下的；还没有写过的，回 os.ErrNotExist
func ReadReport(file string) (Report, error) {
	f, err := os.Open(file)
	if err != nil {
		return Report{}, err
	}
	defer f.Close()
	content, err := io.ReadAll(io.LimitReader(f, maxReportBytes))
	if err != nil {
		return Report{}, err
	}
	var report Report
	return report, json.Unmarshal(content, &report)
}

// write 整个写好再换上：读的那一边不会看到一半
func (r Report) write(file string) error {
	content, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".health-")
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err = errors.Join(err, f.Chmod(0o644), f.Close()); err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
