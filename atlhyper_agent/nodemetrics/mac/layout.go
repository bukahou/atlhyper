package mac

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"AtlHyper/common/logger"
)

var log = logger.Module("NodeMetrics")

// askAgain 上一次没有问到时，隔多久再问
const askAgain = time.Minute

// diskBook 记着盘是怎么摆的：多了、少了一个 diskN 才再问一次，平时不起别的程序
type diskBook struct {
	ask    func() (Layout, error)
	known  Layout
	asked  []string // 是照哪几个 diskN 问的
	failed time.Time
}

// layout 现在有 disks 这几个，系统在 root 那一个上
func (b *diskBook) layout(disks []string, root string) Layout {
	if (b.known.Physical == nil || !slices.Equal(b.asked, disks)) && time.Since(b.failed) >= askAgain {
		layout, err := b.ask()
		if err != nil {
			log.Warn("没有问到盘是怎么摆的，一会儿再问", "err", err)
			b.failed = time.Now()
		} else {
			b.known, b.asked, b.failed = layout, disks, time.Time{}
		}
	}
	if b.known.Physical == nil { // 一次都没有问到过：只说得出系统盘
		return Layout{Physical: map[string]bool{"disk0": true, root: true}}
	}
	return b.known
}

// parseLayout 读 diskutil list -plist 的两份（换成 JSON 的）：只列真的盘的，与全部的
func parseLayout(physical, all []byte) (Layout, error) {
	type listing struct {
		WholeDisks []string
		Disks      []struct {
			DeviceIdentifier   string
			APFSPhysicalStores []struct{ DeviceIdentifier string }
		} `json:"AllDisksAndPartitions"`
	}
	var real, every listing
	if err := errors.Join(json.Unmarshal(physical, &real), json.Unmarshal(all, &every)); err != nil {
		return Layout{}, fmt.Errorf("读不懂 diskutil 说的：%w", err)
	}
	if len(real.WholeDisks) == 0 {
		return Layout{}, errors.New("diskutil 说一块盘都没有")
	}
	layout := Layout{Physical: map[string]bool{}, Stores: map[string]string{}}
	for _, disk := range real.WholeDisks {
		layout.Physical[disk] = true
	}
	for _, disk := range every.Disks {
		if len(disk.APFSPhysicalStores) > 0 { // Fusion 盘有两个，读写多的是前面那个
			layout.Stores[disk.DeviceIdentifier] = wholeDisk(disk.APFSPhysicalStores[0].DeviceIdentifier)
		}
	}
	return layout, nil
}
