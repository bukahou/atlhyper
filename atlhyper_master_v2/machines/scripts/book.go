package scripts

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/machines/items"
	"AtlHyper/model_v3/machine"
)

const (
	// keptRuns 每个脚本留最近几次
	keptRuns = 64
	// readingFresh 最近这么久之内看到过这台机器的脚本，才说现在怎样
	readingFresh = 5 * time.Minute
	// keptGone 机器上已经没有了的脚本留多久
	keptGone = 14 * day
)

// Record 一个脚本的记录
type Record struct {
	At     time.Time `json:"at"`               // 最近一次看到它（那台机器的时钟）
	First  time.Time `json:"first"`            // 知道的最早一次什么时候开始
	Paused bool      `json:"paused,omitempty"` // 定时器停着
	Runs   []Run     `json:"runs"`             // 最近的几次，旧的在前
	Breaks []span    `json:"breaks,omitempty"` // 早先比平时长出一截的间断
}

// Run 跑的一次
type Run = machine.ScriptRun

// Script 一个脚本现在怎样
type Script struct {
	items.Entry[Record]
	Builtin bool // 系统自带的
	Gone    bool // 机器上已经没有它了
	// Every 平时隔多久，0 = 说不出来；Judging 判不判它没按时跑
	Every    time.Duration
	Judging  Judging
	Late     bool
	Expected time.Time // 该跑的时刻；不判时为零
}

// Offline 一台机器没有声音的那几段（结束的），与它最近一次开机；不知道的为空
type Offline interface {
	OffSpans(ctx context.Context, machineID string) (off []Span, bootedAt time.Time)
}

// Span 从什么时候到什么时候
type Span = span

// Book 各台机器上的脚本
type Book struct {
	store   *items.Store[Record]
	offline Offline
	now     func() time.Time
	seen    items.Clock
}

// NewBook 见 Load
func NewBook(repo database.MachineItemRepository, offline Offline, now func() time.Time) *Book {
	return &Book{store: items.NewStore[Record](repo, string(machine.ScriptTimer), string(machine.ScriptCron)), offline: offline, now: now, seen: items.NewClock(now, readingFresh)}
}

// Load 启动时从库里读回
func (b *Book) Load(ctx context.Context) error { return b.store.Load(ctx) }

// Save 把改了的写库，太久没看到的拿掉
func (b *Book) Save(ctx context.Context) {
	b.store.Save(ctx)
	now := b.now()
	b.store.Sweep(ctx, func(e items.Entry[Record]) bool { return now.Sub(e.SeenAt) > keptGone })
}

// SetQuiet 让一个脚本不提醒，或重新提醒
func (b *Book) SetQuiet(ctx context.Context, ref items.Ref, quiet bool) error {
	return b.store.SetQuiet(ctx, ref, quiet)
}

// ForgetMachine 吊销了的机器
func (b *Book) ForgetMachine(machineID string) {
	b.store.ForgetMachine(machineID)
	b.seen.Forget(machineID)
}

// Note 记下快照里一台机器的脚本
func (b *Book) Note(ctx context.Context, machineID string, list []machine.Script) {
	if len(list) == 0 {
		return
	}
	latest, size := time.Time{}, 0
	for _, s := range list {
		latest, size = later(latest, s.At), size+len(s.Runs)
	}
	if !b.seen.Advance(machineID, latest, size) { // size：隔一阵会带上早先的几次，时刻没变
		return // 同一份又来了一遍
	}
	off, _ := b.offline.OffSpans(ctx, machineID)
	for i := range list {
		s := &list[i]
		b.store.Update(items.Ref{MachineID: machineID, Kind: string(s.Kind), Name: s.Name, Owner: s.User}, func(e *items.Entry[Record]) bool {
			runs, added, changed := mergeRuns(e.State.Runs, s.Runs)
			// 只是又看到一次的，隔一阵才写库
			worthSaving := changed || e.State.Paused != s.Paused || b.now().Sub(e.SeenAt) > time.Hour
			if worthSaving {
				e.SeenAt = b.now()
			}
			e.State.At, e.State.Paused = later(e.State.At, s.At), s.Paused
			if !changed {
				return worthSaving
			}
			if e.State.First.IsZero() || runs[0].Start.Before(e.State.First) {
				e.State.First = runs[0].Start
			}
			e.State.Runs = runs[max(0, len(runs)-keptRuns):]
			if added {
				e.State.Breaks = rhythmOf(historyOf(*e, runs, off)).breaks
			}
			return true
		})
	}
}

// mergeRuns 新看到的并进来，按开始的时刻认，旧的在前；一次都没变时 changed 为假。时刻只留到秒：库里也只存到秒
func mergeRuns(known, seen []Run) (out []Run, added, changed bool) {
	out = slices.Clone(known)
	for _, run := range seen {
		run.Start = run.Start.UTC().Truncate(time.Second)
		i := slices.IndexFunc(out, func(k Run) bool { return k.Start.Equal(run.Start) })
		switch {
		case i < 0:
			out, added, changed = append(out, run), true, true
		case run.Result != machine.RunUnknown && out[i].Result != run.Result:
			out[i], changed = run, true
		}
	}
	slices.SortStableFunc(out, func(a, b Run) int { return a.Start.Compare(b.Start) })
	return out, added, changed
}

func historyOf(e items.Entry[Record], runs []Run, off []span) history {
	h := history{breaks: e.State.Breaks, off: off, byTimer: e.Kind == string(machine.ScriptTimer)}
	for _, run := range runs {
		h.starts = append(h.starts, run.Start)
	}
	return h
}

// Of 一台机器上的脚本：客户自己的在前，都按名字排
func (b *Book) Of(ctx context.Context, machineID string) []Script {
	entries := b.store.Of(machineID)
	if len(entries) == 0 {
		return nil
	}
	off, booted := b.offline.OffSpans(ctx, machineID)
	latest, fresh := b.seen.Latest(machineID)
	out := make([]Script, 0, len(entries))
	for _, e := range entries {
		s := Script{Entry: e, Builtin: e.Kind == string(machine.ScriptTimer) && IsBuiltin(e.Name), Gone: fresh && latest.Sub(e.State.At) > readingFresh}
		r := rhythmOf(historyOf(e, e.State.Runs, off))
		s.Every = r.every
		switch {
		case !fresh || s.Gone:
			s.Judging = JudgingNoReading
		case e.Quiet:
			s.Judging = JudgingQuiet
		case e.State.Paused:
			s.Judging = JudgingPaused
		case s.Builtin:
			s.Judging = JudgingBuiltin
		default:
			w := watching{since: e.State.First, now: e.State.At, back: booted}
			if n := len(e.State.Runs); n > 0 {
				w.last = e.State.Runs[n-1].Start
			}
			for _, o := range off {
				w.back = later(w.back, o.To)
			}
			expected := r.expect(w)
			s.Judging, s.Late, s.Expected = expected.judging, expected.late, expected.expected
		}
		out = append(out, s)
	}
	slices.SortStableFunc(out, func(a, b Script) int { return boolRank(a.Builtin) - boolRank(b.Builtin) })
	return out
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}
