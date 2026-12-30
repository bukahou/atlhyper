package logshape

import (
	"time"

	"AtlHyper/atlhyper_agent_v2/service/machineintake/quota"
	"AtlHyper/model_v3/machine"
)

// Limits 各台机器收了多少日志
type Limits struct{ quota *quota.Quota }

// NewLimits 零起步；Station 重启之后重新数
func NewLimits() *Limits { return &Limits{quota.NewQuota(machine.MaxLogBytesPerMinute)} }

// Admit 这一批里收得下的留在 b 里。later 为真 = 这一分钟到得太多了，整批晚点再送。
// 没有交出去的要 undo：再送来时不能算两遍
func (l *Limits) Admit(id, name string, b *Batch, now time.Time) (undo func(), later bool) {
	items := make([]quota.Item, len(b.Records))
	for i, r := range b.Records {
		items[i] = quota.Item{At: r.At, Size: r.Size, Count: 1}
	}
	keep, undo, later := l.quota.Admit(id, name, items, now)
	if later {
		return nil, true
	}
	kept := make([]Record, 0, len(b.Records))
	for i, r := range b.Records {
		if keep[i] {
			kept = append(kept, r)
		}
	}
	b.Records = kept
	return undo, false
}

// Drops 最近一小时里各台有多少没有收；都收下了的不列
func (l *Limits) Drops(now time.Time) []machine.LogDrop {
	out := []machine.LogDrop{}
	for _, d := range l.quota.Drops(now) {
		out = append(out, machine.LogDrop{Machine: d.Machine, Lines: d.Count, Bytes: d.Bytes, LastAt: d.LastAt})
	}
	return out
}
