package updates

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/machine"
)

var log = logger.Module("MachineUpdates")

// Phase 到哪一步了：在等、叫过了，之后是那台机器说的（machine.UpdatePhase）
type Phase string

const (
	Queued      Phase = "queued" // 等前面的几台
	Asked       Phase = "asked"  // 下一次来问时就告诉它；那台机器一分钟问一次
	Downloading       = Phase(machine.UpdateDownloading)
	Replacing         = Phase(machine.UpdateReplacing)
	Done              = Phase(machine.UpdateDone)
	Failed            = Phase(machine.UpdateFailed)
)

// waitAtMost 叫过之后，一步最多等多久。都比那台机器自己的时限长，由它来说为什么没有换成；等不到它说才由这边算
var waitAtMost = map[Phase]time.Duration{
	Asked:       5 * time.Minute,
	Downloading: 35 * time.Minute, // 试三次，一次最多十分钟
	Replacing:   15 * time.Minute, // 三分钟看成不成，两次重启各等它把手里的送完
}

// Working 正在换，不是在等，也没有做完
func (p Phase) Working() bool { return waitAtMost[p] > 0 }

// Update 一台机器最近的一次更新
type Update struct {
	ID            string
	Version, From string
	By            string // 谁点的；自动的为空
	AskedAt       time.Time
	Phase         Phase
	PhaseAt       time.Time
	Reason        machine.UpdateReason // 没有换成时
}

// Target 现在能换的一台：上面的比主控带着的旧、能从网页换、在送数据
type Target struct {
	MachineID, Name string
	Version, From   string
}

// Fleet 各台机器现在怎样（machines.Service 满足）
type Fleet interface {
	// Clusters 登记着机器的集群
	Clusters() []string
	// Updatable 一个集群里现在能换的，按名字排
	Updatable(clusterID string) []Target
	// ClusterOf 一台机器在哪个集群；没有这台时 ok 为假
	ClusterOf(machineID string) (clusterID string, ok bool)
}

// Book 各台最近的一次。内存里一份、库里一份，先写库
type Book struct {
	repo  database.MachineUpdateRepository
	fleet Fleet
	now   func() time.Time

	mu     sync.Mutex
	latest map[string]Update // 机器的编号 →
	auto   map[string]bool   // 集群 → 开着自动更新
}

// NewBook 还没有读回来，见 Load
func NewBook(repo database.MachineUpdateRepository, fleet Fleet, now func() time.Time) *Book {
	return &Book{repo: repo, fleet: fleet, now: now, latest: map[string]Update{}, auto: map[string]bool{}}
}

// Latest 一台最近的一次；从来没有过时 ok 为假
func (b *Book) Latest(machineID string) (u Update, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	u, ok = b.latest[machineID]
	return u, ok
}

// Wanted 要告诉那台机器去做的那一次的编号；没有为空
func (b *Book) Wanted(machineID string) string {
	if u, _ := b.Latest(machineID); u.Phase.Working() {
		return u.ID
	}
	return ""
}

// Auto 这个集群开没开自动更新
func (b *Book) Auto(clusterID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.auto[clusterID]
}

// SetAuto 开、关自动更新。关掉不影响已经在排的
func (b *Book) SetAuto(ctx context.Context, clusterID string, on bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.repo.SetAuto(ctx, clusterID, on); err != nil {
		return err
	}
	b.auto[clusterID] = on
	return nil
}

// ForgetMachine 吊销了的，不再记着
func (b *Book) ForgetMachine(machineID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.latest, machineID)
}

// Request 排上这几台；machineIDs 为空 = 这个集群里能换的全部。返回排上了几台：已经在排、在换的，现在不能换的，都不算
func (b *Book) Request(ctx context.Context, clusterID string, machineIDs []string, by string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err := b.queue(ctx, clusterID, machineIDs, by)
	if err == nil {
		err = b.next(ctx, clusterID)
	}
	return n, err
}

func (b *Book) queue(ctx context.Context, clusterID string, machineIDs []string, by string) (int, error) {
	changes := map[string]Update{}
	for _, t := range b.fleet.Updatable(clusterID) {
		if len(machineIDs) > 0 && !slices.Contains(machineIDs, t.MachineID) {
			continue
		}
		if now := b.latest[t.MachineID]; now.Phase == Queued || now.Phase.Working() {
			continue
		}
		id, err := newUpdateID()
		if err != nil {
			return 0, err
		}
		changes[t.MachineID] = Update{ID: id, Version: t.Version, From: t.From, By: by, AskedAt: b.stamp(), Phase: Queued, PhaseAt: b.stamp()}
	}
	return len(changes), b.save(ctx, changes)
}

// Report 那台机器说到哪一步了。对不上编号的是以前的，不理；等不到它、已经算没有换成的，它后来说的照样记下
func (b *Book) Report(ctx context.Context, machineID string, said machine.UpdateReport) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	u, ok := b.latest[machineID]
	if !ok || said.ID != u.ID || Phase(said.Phase) == u.Phase && said.Reason == u.Reason || u.Phase == Done || u.Phase == Failed && u.Reason != machine.ReasonNoAnswer {
		return nil
	}
	clusterID, ok := b.fleet.ClusterOf(machineID)
	if !ok {
		return nil
	}
	if err := b.move(ctx, clusterID, machineID, Phase(said.Phase), said.Reason); err != nil {
		return err
	}
	return b.next(ctx, clusterID)
}

// move 换一步。没有换成的，后面在排的都撤掉
func (b *Book) move(ctx context.Context, clusterID, machineID string, phase Phase, reason machine.UpdateReason) error {
	u := b.latest[machineID]
	u.Phase, u.Reason, u.PhaseAt = phase, reason, b.stamp()
	if phase == Done || phase == Failed {
		log.Info("外面的机器更新完了", "cluster", clusterID, "machine", machineID, "from", u.From, "to", u.Version, "result", phase, "reason", reason)
	}
	var behind []string
	if phase == Failed {
		behind = b.in(clusterID, func(u Update) bool { return u.Phase == Queued })
	}
	return b.save(ctx, map[string]Update{machineID: u}, behind...)
}

// Step 隔一会儿看一次：等不到回音的算没有换成，轮到的叫它换，开着自动更新的看看有没有新的一版
func (b *Book) Step(ctx context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, clusterID := range b.fleet.Clusters() {
		if err := b.step(ctx, clusterID); err != nil {
			log.Warn("外面的机器的更新没有往下走，一会儿再看", "cluster", clusterID, "err", err)
		}
	}
}

func (b *Book) step(ctx context.Context, clusterID string) error {
	for _, id := range b.in(clusterID, func(u Update) bool { return u.Phase.Working() && b.now().Sub(u.PhaseAt) > waitAtMost[u.Phase] }) {
		if err := b.move(ctx, clusterID, id, Failed, machine.ReasonNoAnswer); err != nil {
			return err
		}
	}
	if b.auto[clusterID] {
		var ids []string
		for _, t := range b.fleet.Updatable(clusterID) { // 给各种系统的程序各有各的版本：没有换成过的那一版停住，别的照换
			if len(b.stuckAt(clusterID, t.Version)) == 0 {
				ids = append(ids, t.MachineID)
			}
		}
		if len(ids) > 0 {
			if _, err := b.queue(ctx, clusterID, ids, ""); err != nil {
				return err
			}
		}
	}
	return b.next(ctx, clusterID)
}

// next 没有在换的时，叫排在最前面的一台换。轮到时已经不用换、没有声音了的不等它
func (b *Book) next(ctx context.Context, clusterID string) error {
	if len(b.in(clusterID, func(u Update) bool { return u.Phase.Working() })) > 0 {
		return nil
	}
	waiting := b.in(clusterID, func(u Update) bool { return u.Phase == Queued })
	if len(waiting) == 0 {
		return nil
	}
	targets := b.fleet.Updatable(clusterID)
	order := func(id string) int {
		return slices.IndexFunc(targets, func(t Target) bool { return t.MachineID == id })
	}
	slices.SortFunc(waiting, func(x, y string) int {
		return cmp.Or(b.latest[x].AskedAt.Compare(b.latest[y].AskedAt), cmp.Compare(order(x), order(y)))
	})
	var gone []string
	for _, id := range waiting {
		i := order(id)
		if i < 0 {
			gone = append(gone, id)
			continue
		}
		u := b.latest[id]
		u.Version, u.From, u.Phase, u.PhaseAt = targets[i].Version, targets[i].From, Asked, b.stamp() // 排着的时候主控可能又换了一版
		return b.save(ctx, map[string]Update{id: u}, gone...)
	}
	return b.save(ctx, nil, gone...)
}

// StoppedAt 这个集群里换成这几版没有换成的几台：有的话，自动更新停在那一版
func (b *Book) StoppedAt(clusterID string, versions ...string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.in(clusterID, func(u Update) bool { return u.Phase == Failed && slices.Contains(versions, u.Version) })
}

func (b *Book) stuckAt(clusterID, version string) []string {
	return b.in(clusterID, func(u Update) bool { return u.Phase == Failed && u.Version == version })
}

// in 一个集群里最近的一次是 which 那样的几台
func (b *Book) in(clusterID string, which func(Update) bool) []string {
	var out []string
	for id, u := range b.latest {
		if cluster, ok := b.fleet.ClusterOf(id); ok && cluster == clusterID && which(u) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}
