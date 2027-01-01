package machines

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"AtlHyper/model_v3/agentproto"
)

// 转交数据的上限。攒在内存里的只是「正在等 Station 取走、存下」的，机器那边都还留着，满了让它晚点再送
const (
	// maxBatchBytes 一批最大多少（压缩之后）：一次抓取约 10 KB，留足余量
	maxBatchBytes = 4 << 20
	// maxAppBatchBytes 应用送来的一次最大多少：512 段链路压缩后几十 KB
	maxAppBatchBytes = 1 << 20
	// 合计、一个集群、一台机器的一种最多占多少。一个集群的 Station 慢了，占不满别的集群的。
	// 合计与一个集群里：日志与应用的合起来只用得到一半，应用的只用得到四分之一。应用狂打，机器的指标与日志也收得下
	maxHeldBytes        = 32 << 20
	maxHeldPerCluster   = 16 << 20
	maxHeldPerMachine   = maxBatchBytes
	maxTakeBytes        = 4 << 20 // Station 一次最多取走多少
	maxTakeBatches      = 64
	stationGoneAfter    = 30 * time.Second // Station 上一次来取之后多久没再来，当成没连着：交给采集器可能要等十秒
	defaultReceiptLimit = 25 * time.Second // 一批从送到到 Station 说存下，最多等多久
)

var (
	// errNoStation 这个集群没有 Station 来取
	errNoStation = errors.New("这个集群的 Station 没有来取")
	// errTooMuchHeld 等着的太多了
	errTooMuchHeld = errors.New("等着转交的数据太多")
)

// relay 一批数据从机器手里到 Station 手里：机器的那次请求等在这里，Station 说存下了才回去。
// 等不到（没人取、取走了没有回音、机器自己断了）的不留：机器没得到「收下了」，会再送
type relay struct {
	now          func() time.Time
	receiptLimit time.Duration
	draining     chan struct{} // 关掉 = 主控要停了：等着的都当场让机器晚点再送

	mu       sync.Mutex
	held     holding
	clusters map[string]*clusterRelay
}

// batchLimit 一批最大多少；heldPerMachine 一台机器的这一种最多占多少
func batchLimit(signal string) int64 {
	if agentproto.SignalRank(signal) == agentproto.RankApps {
		return maxAppBatchBytes
	}
	return maxBatchBytes
}

func heldPerMachine(signal string) int64 {
	if agentproto.SignalRank(signal) == agentproto.RankApps {
		return maxAppBatchBytes
	}
	return maxHeldPerMachine
}

// holding 占着多少字节，按谁先谁后分（agentproto.SignalRank）
type holding [agentproto.RankApps + 1]int64

func (h *holding) add(signal string, size int64) { h[agentproto.SignalRank(signal)] += size }

// of 排在 rank 与它后面的一共占着多少
func (h *holding) of(rank int) (held int64) {
	for _, size := range h[rank:] {
		held += size
	}
	return held
}

// fits 每往后一种，用得到的少一半：前面的总有地方
func (h *holding) fits(signal string, size, limit int64) bool {
	for rank := range agentproto.SignalRank(signal) + 1 {
		if h.of(rank)+size > limit>>rank {
			return false
		}
	}
	return true
}

// source 一台机器的一种数据
type source struct{ machineID, signal string }

type clusterRelay struct {
	held       holding
	perMachine map[source]int64
	waiting    []*parcel          // 等着被取走：按 agentproto.SignalRank 排，同一种的先来的在前
	taken      map[string]*parcel // 取走了、还没有回音，按编号
	arrived    chan struct{}      // 有新的来时关掉，换一个新的

	polling   int       // 正挂着等的有几条
	lastPoll  time.Time // 最近一条结束的时刻
	openSince time.Time // 从什么时候起一直有 Station 在取
}

// parcel 一批，与等着它的那次请求
type parcel struct {
	batch   agentproto.MachineBatch
	outcome chan string // 容量 1：只送一次，等的人走了也不挡
}

func newRelay(now func() time.Time) *relay {
	return &relay{now: now, receiptLimit: defaultReceiptLimit, draining: make(chan struct{}), clusters: map[string]*clusterRelay{}}
}

func (r *relay) cluster(id string) *clusterRelay {
	c := r.clusters[id]
	if c == nil {
		c = &clusterRelay{perMachine: map[source]int64{}, taken: map[string]*parcel{}, arrived: make(chan struct{})}
		r.clusters[id] = c
	}
	return c
}

func (c *clusterRelay) open(now time.Time) bool {
	return c.polling > 0 || !c.lastPoll.IsZero() && now.Sub(c.lastPoll) <= stationGoneAfter
}

// openSince 这个集群的 Station 从什么时候起一直在取；没有在取时 ok 为假
func (r *relay) openSince(clusterID string) (since time.Time, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.clusters[clusterID]
	if c == nil || !c.open(r.now()) {
		return time.Time{}, false
	}
	return c.openSince, true
}

// reserve 收请求体之前先占住 size 字节；没有 Station 在取、占不下时不收。用完要 release
func (r *relay) reserve(clusterID, machineID, signal string, size int64) (release func(), err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.clusters[clusterID]
	if c == nil || !c.open(r.now()) {
		return nil, errNoStation
	}
	from := source{machineID, signal}
	if !r.held.fits(signal, size, maxHeldBytes) || !c.held.fits(signal, size, maxHeldPerCluster) || c.perMachine[from]+size > heldPerMachine(signal) {
		return nil, errTooMuchHeld
	}
	r.add(c, from, size)
	return sync.OnceFunc(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.add(c, from, -size)
	}), nil
}

func (r *relay) add(c *clusterRelay, from source, size int64) {
	r.held.add(from.signal, size)
	c.held.add(from.signal, size)
	if c.perMachine[from] += size; c.perMachine[from] <= 0 {
		delete(c.perMachine, from)
	}
}

// send 排进去、等回音。返回 agentproto.Outcome*；没有等到的是 OutcomeLater
func (r *relay) send(ctx context.Context, clusterID string, batch agentproto.MachineBatch) string {
	p := &parcel{batch: batch, outcome: make(chan string, 1)}
	r.mu.Lock()
	c := r.cluster(clusterID)
	c.enqueue(p)
	close(c.arrived)
	c.arrived = make(chan struct{})
	r.mu.Unlock()
	defer r.forget(c, p)

	limit := time.NewTimer(r.receiptLimit)
	defer limit.Stop()
	select {
	case outcome := <-p.outcome:
		return outcome
	case <-limit.C:
	case <-ctx.Done():
	case <-r.draining:
	}
	return agentproto.OutcomeLater
}

func (c *clusterRelay) enqueue(p *parcel) {
	rank := agentproto.SignalRank(p.batch.Signal)
	at := slices.IndexFunc(c.waiting, func(other *parcel) bool { return agentproto.SignalRank(other.batch.Signal) > rank })
	if at < 0 {
		at = len(c.waiting)
	}
	c.waiting = slices.Insert(c.waiting, at, p)
}

func (r *relay) forget(c *clusterRelay, p *parcel) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(c.taken, p.batch.ID)
	c.waiting = slices.DeleteFunc(c.waiting, func(other *parcel) bool { return other == p })
}

// take Station 来取：有就马上带走，没有就等到 ctx 结束，那时是空的
func (r *relay) take(ctx context.Context, clusterID string) []agentproto.MachineBatch {
	r.mu.Lock()
	c := r.cluster(clusterID)
	if now := r.now(); !c.open(now) {
		c.openSince = now
	}
	c.polling++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		c.polling--
		c.lastPoll = r.now()
	}()
	for {
		r.mu.Lock()
		batches, arrived := c.next(), c.arrived
		r.mu.Unlock()
		if len(batches) > 0 {
			return batches
		}
		select {
		case <-ctx.Done():
			return nil
		case <-arrived:
		}
	}
}

// next 从前往后取，到一次的上限为止；第一批再大也带走
func (c *clusterRelay) next() []agentproto.MachineBatch {
	var out []agentproto.MachineBatch
	size := 0
	for len(c.waiting) > 0 && len(out) < maxTakeBatches {
		p := c.waiting[0]
		if size += len(p.batch.Body); len(out) > 0 && size > maxTakeBytes {
			break
		}
		c.waiting = c.waiting[1:]
		c.taken[p.batch.ID] = p
		out = append(out, p.batch)
	}
	return out
}

// settle Station 的回执：只认这个集群取走的；等的人已经走了的不管
func (r *relay) settle(clusterID string, receipts []agentproto.MachineReceipt) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.clusters[clusterID]
	if c == nil {
		return
	}
	for _, receipt := range receipts {
		p := c.taken[receipt.ID]
		if p == nil {
			continue
		}
		delete(c.taken, receipt.ID)
		switch receipt.Outcome {
		case agentproto.OutcomeStored, agentproto.OutcomeRefused:
			p.outcome <- receipt.Outcome
		default:
			p.outcome <- agentproto.OutcomeLater
		}
	}
}
