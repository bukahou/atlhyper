package hosthealth

import (
	"cmp"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// record 一样东西（一块盘、一组软 RAID、一个池、一台的内存）记着什么
type record struct {
	Part  model.HealthPart `json:"part"`
	Model string           `json:"model,omitempty"`
	Size  int64            `json:"size,omitempty"`
	// Device 现在叫什么。重启之后 sda、sdb 会对调：记录跟着盘走，不跟着名字走
	Device string  `json:"device,omitempty"`
	Points []point `json:"points,omitempty"`

	// Always 从第一次看见就这样的，与那时有多重；更重了才算新的。Told 后来才有的，从什么时候起
	Always  map[model.HealthCode]int64     `json:"always,omitempty"`
	Told    map[model.HealthCode]time.Time `json:"told,omitempty"`
	Learned bool                           `json:"learned"`

	// Base 读不出的几项从几个算起：第一次看见时的，或上一次不再变多时的；Grew 最近一次变多是哪一次读到的
	Base map[string]int64     `json:"base,omitempty"`
	Grew map[string]time.Time `json:"grew,omitempty"`
	Seen map[string]int64     `json:"seen,omitempty"` // 上一次读到的

	// Counted 内存纠错数到几了（开机以来，重启归零）；Added 哪一个小时多了几次
	Counted *metrics.MemoryErrors `json:"counted,omitempty"`
	Added   []added               `json:"added,omitempty"`

	now     []fact    // 上一次读到时的几样不对；主控重启之后要等再送来一次
	missing time.Time // 从什么时候起不在送来的里面
	unread  time.Time // 从什么时候起读不到这一种
	saved   string    // 库里现在的样子
}

type added struct {
	Hour                   time.Time `json:"hour"`
	Corrected, Uncorrected int64
}

// fact 现在的一样不对；level 有多重，与第一次看见时的比
type fact struct {
	model.HealthFinding
	level int64
}

// sectorCounts 读不出的几项。换掉了的只看机械盘：固态盘换掉用坏的块是平常的事
func sectorCounts(d *metrics.DiskHealth) map[string]int64 {
	out := map[string]int64{}
	for name, n := range map[string]*int64{metrics.SMARTPending: d.Pending, metrics.SMARTUncorrectable: d.Uncorrectable, metrics.SMARTReallocated: d.Reallocated} {
		if n != nil && (name != metrics.SMARTReallocated || d.Kind == "hdd") {
			out[name] = *n
		}
	}
	return out
}

// noteDisk 记下一次读数；不是新读的什么都不变
func (r *record) noteDisk(d *metrics.DiskHealth) {
	r.Device = d.Device
	if d.ReadAt == nil {
		return
	}
	r.Points = addPoint(r.Points, pointOf(d))
	if r.Base == nil {
		r.Base, r.Grew = map[string]int64{}, map[string]time.Time{}
	}
	now := sectorCounts(d)
	for name, n := range now {
		base, known := r.Base[name]
		if !known {
			r.Base[name] = n
			continue
		}
		before, had := r.Seen[name]
		if !had {
			before = base
		}
		switch {
		case n <= base: // 写过一遍又读得出了
			r.Base[name] = n
			delete(r.Grew, name)
		case n > before || r.Grew[name].IsZero():
			r.Grew[name] = *d.ReadAt
		case d.ReadAt.Sub(r.Grew[name]) >= model.HealthGrowingDays*day:
			r.Base[name] = n
			delete(r.Grew, name)
		}
	}
	r.Seen = now
	r.note(diskFacts(d, r), *d.ReadAt)
}

// noteMemory 数新多出来的几次；第一次看见时已有的不算
func (r *record) noteMemory(m *metrics.MemoryErrors, now time.Time) {
	more := func(n, before int64) int64 {
		if n < before { // 重启过，从 0 数起
			return n
		}
		return n - before
	}
	if r.Counted != nil {
		one := added{Hour: now.UTC().Truncate(time.Hour), Corrected: more(m.Corrected, r.Counted.Corrected), Uncorrected: more(m.Uncorrected, r.Counted.Uncorrected)}
		if last := len(r.Added) - 1; one.Corrected+one.Uncorrected > 0 && last >= 0 && r.Added[last].Hour.Equal(one.Hour) {
			r.Added[last].Corrected += one.Corrected
			r.Added[last].Uncorrected += one.Uncorrected
		} else if one.Corrected+one.Uncorrected > 0 {
			r.Added = append(r.Added, one)
		}
	}
	r.Counted = &metrics.MemoryErrors{Corrected: m.Corrected, Uncorrected: m.Uncorrected}
	r.Added = slices.DeleteFunc(r.Added, func(a added) bool { return now.Sub(a.Hour) >= day })
	r.note(memoryFacts(r), now)
}

// note 后来才有的、比第一次看见时更重的记下从什么时候起；没有了的拿掉
func (r *record) note(facts []fact, at time.Time) {
	if r.Always == nil { // 空的不写进库，读回来是 nil：两样分开看，⛔ 不把另一样也清掉
		r.Always = map[model.HealthCode]int64{}
	}
	if r.Told == nil {
		r.Told = map[model.HealthCode]time.Time{}
	}
	here := map[model.HealthCode]bool{}
	for _, f := range facts {
		here[f.Code] = true
		always, known := r.Always[f.Code]
		switch {
		case !r.Learned:
			r.Always[f.Code] = f.level
		case known && f.level <= always:
			r.Always[f.Code] = f.level
			delete(r.Told, f.Code)
		case r.Told[f.Code].IsZero():
			r.Told[f.Code] = at
		}
	}
	for code := range r.Always {
		if !here[code] {
			delete(r.Always, code)
		}
	}
	for code := range r.Told {
		if !here[code] {
			delete(r.Told, code)
		}
	}
	r.Learned, r.now = true, append([]fact{}, facts...)
}

// findings 写给页面的；r 为 nil（还没有记过）时都当成第一次看见
func (r *record) findings(facts []fact) []model.HealthFinding {
	out := []model.HealthFinding{}
	for _, f := range facts {
		f.Known = f.Code == model.HealthSectorsBad || r == nil || r.Told[f.Code].IsZero()
		out = append(out, f.HealthFinding)
	}
	order := model.HealthCodes()
	slices.SortStableFunc(out, func(a, b model.HealthFinding) int {
		return cmp.Or(cmp.Compare(toneRank(a.Tone), toneRank(b.Tone)), cmp.Compare(slices.Index(order, a.Code), slices.Index(order, b.Code)))
	})
	return out
}

func toneRank(t model.Tone) int {
	return slices.Index([]model.Tone{model.ToneCrit, model.ToneWarn, model.ToneOK, model.ToneUnknown}, t)
}
