package aiops

import (
	"sort"
	"time"
)

// 来龙去脉里一个时刻是什么（IncidentMoment.Kind）。前三种只有调查定位到代码时才有
const (
	MomentChanged   = "changed"    // 写出错那几行的提交
	MomentLive      = "live"       // 那次改动随发布上线
	MomentFirstSeen = "first_seen" // 这种错误第一次出现（与这一起的开始不是同一刻时）
	MomentRelease   = "release"    // 计划内的发布开始
	MomentStarted   = "started"    // 出问题
	MomentReopened  = "reopened"   // 恢复之后又出问题（这一轮最近的一次）
	MomentOverdue   = "overdue"    // 计划内的中断转成正常故障
	MomentRecovered = "recovered"  // 恢复：最后一段坏着的结束（IncidentEpisodes.EndedAt）
	MomentClosed    = "closed"     // 确认恢复，关闭
)

// IncidentMoment 来龙去脉里的一个时刻
type IncidentMoment struct {
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	// NotAfter 只知道不晚于这一刻（上线、第一次出现早于能查到的记录）
	NotAfter bool `json:"notAfter"`
	// Ref、URL changed：提交的短号与它的页面；其余为空串
	Ref string `json:"ref"`
	URL string `json:"url"`
}

// IncidentRelease 计划内中断背后的那次发布
type IncidentRelease struct {
	At time.Time `json:"at"`
	// From、To 换镜像的前后标签；不是换镜像、镜像没有标签为空串
	From string `json:"from"`
	To   string `json:"to"`
}

// sameMoment 差在这么多以内就是同一个时刻，不另列
const sameMoment = time.Minute

// MomentsOf 事件自己的几个时刻，早的在前：计划内的发布 → 出问题 → 又出问题 → 转成正常故障 → 恢复 → 关闭；没有的不列。
// 须在 ActualRecovery、ExpectedRelease 补完之后调用
func MomentsOf(d *IncidentDetail) []IncidentMoment {
	out := []IncidentMoment{}
	add := func(kind string, at time.Time) {
		if !at.IsZero() {
			out = append(out, IncidentMoment{Kind: kind, At: at.UTC()})
		}
	}
	if d.ExpectedRelease != nil {
		add(MomentRelease, d.ExpectedRelease.At)
	}
	add(MomentStarted, d.StartedAt)
	if d.LastActiveAt.Sub(d.StartedAt) > sameMoment {
		add(MomentReopened, d.LastActiveAt)
	}
	if d.Expected != nil && d.Expected.OverdueAt != nil {
		add(MomentOverdue, *d.Expected.OverdueAt)
	}
	if r := d.ActualRecovery; r != nil && d.Clearing == nil {
		switch {
		case d.EndedAt != nil: // 与列表、标题、通知说的结束是同一刻
			add(MomentRecovered, *d.EndedAt)
		case r.At != nil && !r.At.Before(d.StartedAt):
			add(MomentRecovered, *r.At)
		case r.RiskFellAt != nil:
			add(MomentRecovered, *r.RiskFellAt)
		}
	}
	if d.ResolvedAt != nil {
		add(MomentClosed, *d.ResolvedAt)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}
