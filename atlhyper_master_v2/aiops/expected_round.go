package aiops

import "time"

// ExpectedRound 一次计划内的中断合起来说：维护时段的同一次，或同一次发布，带出了几起、现在各怎样。
// 路由器重启这样的一次会同时断开二十几个对象，只看其中一起说不清是怎么回事
type ExpectedRound struct {
	// Expected 哪一种、叫什么、到什么时候（取其中最近那一起的）
	Expected IncidentExpected `json:"expected"`
	// StartedAt 其中最早那一起开始的时刻
	StartedAt time.Time `json:"startedAt"`
	// Total 一共带出几起 = 下面五项相加
	Total     int `json:"total"`
	Ongoing   int `json:"ongoing"`   // 还断着
	Clearing  int `json:"clearing"`  // 已经回落，正在确认
	Recovered int `json:"recovered"` // 已恢复（含已关闭的）
	Lost      int `json:"lost"`      // 失联关闭，不知道有没有恢复
	Overdue   int `json:"overdue"`   // 转成了正常故障，不再按计划内算
	// ShortestSeconds / LongestSeconds 已经断完（含正在确认）的里，最短、最长的断了多久；一起都没断完为 null
	ShortestSeconds *int64 `json:"shortestSeconds"`
	LongestSeconds  *int64 `json:"longestSeconds"`
}

// LatestExpectedRound 与 head（最近一起计划内的）同一次的各起合起来；head 为 nil 时为 nil。
// 同一次 = 同一种来源、同一个编号，且两起各自从开始到截止的那段有重叠：同一条每周的时段，上一周与这一周不重叠
func LatestExpectedRound(head *Incident, nearby []*Incident) *ExpectedRound {
	if head == nil || head.Expected == nil {
		return nil
	}
	out := &ExpectedRound{Expected: *head.Expected, StartedAt: head.StartedAt}
	for _, inc := range nearby {
		if !sameExpectedRound(head, inc) {
			continue
		}
		out.add(inc)
	}
	return out
}

func sameExpectedRound(head, inc *Incident) bool {
	if inc.ID == head.ID {
		return true
	}
	a, b := head.Expected, inc.Expected
	return b != nil && b.Kind == a.Kind && b.Ref == a.Ref && inc.StartedAt.Before(a.Until) && head.StartedAt.Before(b.Until)
}

func (r *ExpectedRound) add(inc *Incident) {
	r.Total++
	if inc.StartedAt.Before(r.StartedAt) {
		r.StartedAt = inc.StartedAt
	}
	switch live := inc.State == StateWarning || inc.State == StateIncident; {
	case !inc.IsExpected():
		r.Overdue++
		return
	case live && inc.Clearing == nil:
		r.Ongoing++
		return
	case live:
		r.Clearing++
	case inc.Recovery().Lost || inc.EndUnknown:
		r.Lost++
		return
	default:
		r.Recovered++
	}
	lasted := inc.ActiveSeconds
	if r.ShortestSeconds == nil || lasted < *r.ShortestSeconds {
		r.ShortestSeconds = &lasted
	}
	if r.LongestSeconds == nil || lasted > *r.LongestSeconds {
		r.LongestSeconds = &lasted
	}
}

// WithoutNotifySettings 去掉维护时段的名字与编号的副本（见 Incident.WithoutNotifySettings）；nil 照旧为 nil
func (r *ExpectedRound) WithoutNotifySettings() *ExpectedRound {
	if r == nil {
		return nil
	}
	cp := *r
	cp.Expected = r.Expected.withoutWindowName()
	return &cp
}
