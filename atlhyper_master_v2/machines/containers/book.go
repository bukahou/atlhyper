package containers

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/machines/items"
	"AtlHyper/model_v3/machine"
)

// Kind 记在库里的种类
const Kind = "container"

const (
	// readingFresh 最近这么久之内看到过这台机器的 Docker，才说现在怎样
	readingFresh = 5 * time.Minute
	// keptGone 删掉了的容器留多久：同名的再起来时，还认得它平时怎样、有没有人让它不提醒
	keptGone = 14 * 24 * time.Hour
)

// Record 一个容器的记录；按名字认，重建之后编号变了也是同一个
type Record struct {
	Last  machine.Container `json:"last"`  // 最近一次看到它在跑时的样子
	At    time.Time         `json:"at"`    // 那是什么时候（那台机器的时钟）
	Since time.Time         `json:"since"` // 这一回从什么时候起一直在；中间停不到 GoneAfter 的不算断
	// Before 前几回，旧的在前
	Before  []Stay   `json:"before,omitempty"`
	Stopped *Stopped `json:"stopped,omitempty"` // 在跑时为 nil
}

// Stay 一回：从起来到停下
type Stay struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// Machines 判的时候要问的
type Machines interface {
	// BootedAt 这台机器最近一次开机；不知道时为零
	BootedAt(machineID string) time.Time
}

// Book 各台机器上的容器
type Book struct {
	store    *items.Store[Record]
	machines Machines
	now      func() time.Time
	seen     items.Clock
}

// NewBook 见 Load
func NewBook(repo database.MachineItemRepository, machines Machines, now func() time.Time) *Book {
	return &Book{store: items.NewStore[Record](repo, Kind), machines: machines, now: now, seen: items.NewClock(now, readingFresh)}
}

// Load 启动时从库里读回
func (b *Book) Load(ctx context.Context) error { return b.store.Load(ctx) }

// Save 把改了的写库；删掉了的，随手起的马上拿掉，别的留一阵
func (b *Book) Save(ctx context.Context) {
	b.store.Save(ctx)
	now := b.now()
	b.store.Sweep(ctx, func(e items.Entry[Record]) bool {
		passing := e.State.Stopped != nil && e.State.Stopped.Settled && e.State.Stopped.Removed && !e.Quiet &&
			(e.State.Last.OneOff || unnamed(e.State.Last) || e.State.Stopped.At.Sub(e.State.Since) < ComposeRan)
		return passing || now.Sub(e.SeenAt) > keptGone
	})
}

// SetQuiet 让一个容器不提醒，或重新提醒
func (b *Book) SetQuiet(ctx context.Context, ref items.Ref, quiet bool) error {
	return b.store.SetQuiet(ctx, ref, quiet)
}

// ForgetMachine 吊销了的机器
func (b *Book) ForgetMachine(machineID string) {
	b.store.ForgetMachine(machineID)
	b.seen.Forget(machineID)
}

// Note 记下快照里一台机器的容器
func (b *Book) Note(machineID string, seen *machine.Containers) {
	if seen == nil || !b.seen.Advance(machineID, seen.At, 0) {
		return
	}
	running := map[string]bool{}
	for i := range seen.List {
		c := seen.List[i]
		running[c.Name] = true
		b.store.Update(items.Ref{MachineID: machineID, Kind: Kind, Name: c.Name}, func(e *items.Entry[Record]) bool { return b.noteRunning(e, c, seen.SeenAt) })
	}
	entries, stops := b.store.Of(machineID), map[items.Ref]time.Time{}
	for _, e := range entries {
		if running[e.Name] {
			continue
		}
		if s := e.State.Stopped; s != nil {
			stops[e.Ref] = s.At
		} else if s, _ := absent(e.State, seen); !s.At.IsZero() {
			stops[e.Ref] = s.At
		}
	}
	booted := b.machines.BootedAt(machineID)
	for _, e := range entries {
		if running[e.Name] {
			continue
		}
		b.store.Update(e.Ref, func(now *items.Entry[Record]) bool { return b.noteAbsent(now, seen, booted, entries, stops) })
	}
}

// saveAfter 只是又看到一次的，隔这么久才写库
const saveAfter = time.Hour

func (b *Book) noteRunning(e *items.Entry[Record], c machine.Container, at time.Time) (changed bool) {
	r := &e.State
	started := at.Add(-time.Duration(c.UptimeSeconds) * time.Second)
	switch {
	case r.At.IsZero():
		r.Since, changed = started, true
	case r.Stopped != nil:
		if r.Stopped.Settled {
			r.Before = append(slices.Clone(r.Before[max(0, len(r.Before)-keptStays+1):]), Stay{From: r.Since, To: r.Stopped.At})
			r.Since = started
		}
		r.Stopped, changed = nil, true
	}
	changed = changed || r.Last.ID != c.ID || b.now().Sub(e.SeenAt) > saveAfter
	r.Last, r.At = c, at
	if changed {
		e.SeenAt = b.now()
	}
	return changed
}

func (b *Book) noteAbsent(e *items.Entry[Record], seen *machine.Containers, booted time.Time, all []items.Entry[Record], stops map[items.Ref]time.Time) (changed bool) {
	now, ok := absent(e.State, seen)
	if !ok {
		return false
	}
	var next Stopped // 换新的，⛔ 不在原处改：别处拿着旧的在读
	if was := e.State.Stopped; was != nil {
		next = *was
	} else {
		next.At, changed = now.At, true
	}
	if now.Removed && !next.Removed {
		next.Removed, changed = true, true
	}
	if !next.Settled && seen.At.Sub(next.At) >= GoneAfter {
		next.Settled, changed = true, true
		if !next.Removed {
			next.Why = whyQuiet(*e, next.At, booted, all, stops)
		}
	}
	if !next.Removed && b.now().Sub(e.SeenAt) > saveAfter { // 还停在那里
		e.SeenAt, changed = b.now(), true
	}
	if changed {
		e.State.Stopped = &next
	}
	return changed
}

// State 一个容器现在怎样
type State string

const (
	Running State = "running"
	Halted  State = "stopped"
	Unknown State = "unknown" // 最近没有看到这台机器的 Docker，或说不出来
)

// Container 一个容器现在怎样
type Container struct {
	items.Entry[Record]
	Now State
}

// alerting 停了，算出了事：要说
func alerting(e items.Entry[Record]) bool {
	s := e.State.Stopped
	return s != nil && s.Settled && !s.Removed && s.Why == "" && !e.Quiet
}

// Alerting 停了，算出了事
func (c *Container) Alerting() bool { return c.Now == Halted && alerting(c.Entry) }

// Of 一台机器上的容器，按名字排，删掉了的不在里面；at 是最近一次看是什么时候，太久没看到的 fresh 为假
func (b *Book) Of(machineID string) (list []Container, at time.Time, fresh bool) {
	at, fresh = b.seen.Latest(machineID)
	for _, e := range b.store.Of(machineID) {
		c := Container{Entry: e, Now: Unknown}
		switch s := e.State.Stopped; {
		case s != nil && s.Removed:
			continue
		case !fresh:
		case s != nil:
			c.Now = Halted
		case at.Sub(e.State.At) < notSeen:
			c.Now = Running
		}
		list = append(list, c)
	}
	return list, at, fresh
}

// Now 一台机器上停了、要说的那几个
type Now struct {
	Stopped []*aiops.ContainerTrouble
	list    map[string]items.Entry[Record]
	fresh   bool
}

// Now since 是机器登记的时刻：那之前就停了的不说
func (b *Book) Now(machineID string, since time.Time) Now {
	_, fresh := b.seen.Latest(machineID)
	out := Now{list: map[string]items.Entry[Record]{}, fresh: fresh}
	for _, e := range b.store.Of(machineID) {
		out.list[e.Name] = e
		if !fresh || !alerting(e) || e.State.Stopped.At.Before(since) {
			continue
		}
		s := e.State.Stopped
		out.Stopped = append(out.Stopped, &aiops.ContainerTrouble{Container: e.Name, Image: e.State.Last.Image, Since: s.At, RanFor: int64(s.At.Sub(e.State.Since).Seconds())})
	}
	return out
}

// Over 之前停了、现在不在 Stopped 里的那一个是为什么：aiops.ItemOver*，又跑起来了的为空；现在说不出它怎样时 known 为假
func (n Now) Over(name string) (over string, known bool) {
	e, ok := n.list[name]
	switch s := e.State.Stopped; {
	case !ok:
		return aiops.ItemOverGone, len(n.list) > 0
	case e.Quiet:
		return aiops.ItemOverQuiet, true
	case s != nil && s.Removed:
		return aiops.ItemOverGone, true
	}
	return "", n.fresh && e.State.Stopped == nil
}
