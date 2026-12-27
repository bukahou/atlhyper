package atlhyper_master_v2

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
)

// 随机情形的剧本：给一个种子，定出一个小集群、各服务平时的样子、中间排的几件事。剧本只是数据，
// 去掉一件事、一个服务仍然放得了（把出问题的缩到最小就靠它）；怎么放在 detection_random_play_test.go

// randomPlan 一个种子的剧本
type randomPlan struct {
	seed uint64
	// opens 从周一零点起第几个小时开始放平时；lasts 平时放完之后放多久
	opens  float64
	lasts  time.Duration
	quiet  time.Duration // 没动静的一段隔多久一份快照
	nodes  int
	apps   []randomApp
	crons  []randomCron
	events []randomEvent // 按先后
	// moreSetup 10001 号起才有的；claimSetup 20001 号起才有的
	moreSetup
	claimSetup
}

// randomApp 一个服务平时的样子
type randomApp struct {
	ns, name string
	want     int
	stateful bool
	recreate bool
	startup  time.Duration
	host     string
	// calls 每个请求平均调用谁几次；waits 跟着它调用的服务变慢
	calls []randomCall
	waits bool
	// direct 自己直接收到的请求（每秒几个，一天的平均），不算上游调过来的
	direct, swing, medianMs, spread, failing float64
	// chatty 平时每秒几条与失败无关的错误日志
	chatty float64
	// office 只有白天有人用；batch 每天这个钟点起有一段批处理
	office bool
	batch  *randomBatch
	// moreTraits 10001 号起才有的；claimTraits 20001 号起才有的
	moreTraits
	claimTraits
}

type randomCall struct {
	to    string
	share float64
}

// randomBatch 每天同一时刻都有的一段：慢几倍、请求几倍
type randomBatch struct {
	hour   float64
	lasts  time.Duration
	slower float64
	busier float64
}

func (b *randomBatch) on(now time.Time) bool {
	if b == nil {
		return false
	}
	from := now.Truncate(24 * time.Hour).Add(time.Duration(b.hour * float64(time.Hour)))
	return !now.Before(from) && now.Before(from.Add(b.lasts))
}

// randomCron 一个定时任务：每隔 every 小时跑一次，takes 这么久
type randomCron struct {
	name  string
	every int
	takes time.Duration
}

// randomEvent 一件事。at 从平时放完那一刻算起；lasts 0 = 到最后都没修好（正常变化里没有这种）
type randomEvent struct {
	kind   string
	target string // 服务、节点、定时任务的名字；对整个集群的为空
	at     time.Duration
	lasts  time.Duration
	// ramp 多久慢慢坏到头；easing 好转花多久（算在 lasts 里）
	ramp, easing time.Duration
	// amount 坏多少：失败的比例、慢几倍、剩几成请求……各种不同；pods 坏几个副本
	amount float64
	slows  float64 // 流量涨的时候跟着慢几倍
	pods   int
	// lives / rests 起来跑多久又坏、好多久
	lives, rests time.Duration
	reason       string
	also         []string // 一次发布带上的另外几个
	// moreDetails 10001 号起才有的；claimDetails 20001 号起才有的
	moreDetails
	claimDetails
}

func (e randomEvent) String() string {
	parts := []string{spanText(e.at), e.kind}
	if e.target != "" {
		parts = append(parts, e.target)
	}
	if len(e.also) > 0 {
		parts = append(parts, "带上 "+strings.Join(e.also, "、"))
	}
	if e.amount != 0 {
		parts = append(parts, fmt.Sprintf("%.3g", e.amount))
	}
	if e.pods > 0 {
		parts = append(parts, fmt.Sprintf("%d 个副本", e.pods))
	}
	if e.lives > 0 {
		parts = append(parts, fmt.Sprintf("坏 %s 好 %s", spanText(e.lives), spanText(e.rests)))
	}
	if e.ramp > 0 {
		parts = append(parts, "慢慢变化 "+spanText(e.ramp))
	}
	if e.easing > 0 {
		parts = append(parts, "慢慢好转 "+spanText(e.easing))
	}
	if e.reason != "" {
		parts = append(parts, e.reason)
	}
	parts = append(append(parts, e.moreDetails.words()...), e.claimDetails.words()...)
	if e.lasts > 0 {
		parts = append(parts, "到 "+spanText(e.at+e.lasts))
	} else {
		parts = append(parts, "一直没好")
	}
	return strings.Join(parts, " ")
}

func (plan *randomPlan) app(name string) *randomApp {
	if i := slices.IndexFunc(plan.apps, func(a randomApp) bool { return a.name == name }); i >= 0 {
		return &plan.apps[i]
	}
	return nil
}

// describe 剧本写成几行（打出来看、最小重现写进回报）
func (plan *randomPlan) describe() string {
	var b strings.Builder
	day := []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}[int(plan.opens/24)%7]
	fmt.Fprintf(&b, "种子 %d：%s %.1f 点起，放 %s；%d 台节点\n", plan.seed, day, math.Mod(plan.opens, 24), spanText(plan.lasts), plan.nodes)
	b.WriteString(plan.moreSetup.words() + plan.claimSetup.words())
	for _, a := range plan.apps {
		fmt.Fprintf(&b, "  %s/%s ×%d", a.ns, a.name, a.want)
		for _, c := range a.calls {
			fmt.Fprintf(&b, " →%s×%.2g", c.to, c.share)
		}
		fmt.Fprintf(&b, " 直接 %.3g/秒 白天 ±%.0f%% 中位 %.0fms 离散 %.2g 平时失败 %.2g%% 启动 %s", a.direct, a.swing*100, a.medianMs, a.spread, a.failing*100, spanText(a.startup))
		for _, on := range []struct {
			when bool
			text string
		}{{a.host != "", "对外"}, {a.stateful, "StatefulSet"}, {a.recreate, "先停再起"}, {a.waits, "跟着下游变慢"}, {a.office, "只有白天用"}, {a.chatty > 0, fmt.Sprintf("平时每秒 %.2g 条错误日志", a.chatty)}} {
			if on.when {
				b.WriteString(" " + on.text)
			}
		}
		b.WriteString(a.moreTraits.words() + a.claimTraits.words())
		if a.batch != nil {
			fmt.Fprintf(&b, " 每天 %.1f 点批处理 %s 慢 %.2g 倍 请求 %.2g 倍", a.batch.hour, spanText(a.batch.lasts), a.batch.slower, a.batch.busier)
		}
		b.WriteString("\n")
	}
	for _, c := range plan.crons {
		fmt.Fprintf(&b, "  定时任务 %s 每 %d 小时，跑 %s\n", c.name, c.every, spanText(c.takes))
	}
	for _, e := range plan.events {
		fmt.Fprintf(&b, "  %s\n", e)
	}
	return b.String()
}

// draw 剧本用的随机数
type draw struct{ *rand.Rand }

func (d draw) chance(p float64) bool { return d.Float64() < p }

func (d draw) between(lo, hi float64) float64 { return lo + (hi-lo)*d.Float64() }

// spread 按对数均匀：小的与大的一样容易抽到
func (d draw) spread(lo, hi float64) float64 { return lo * math.Pow(hi/lo, d.Float64()) }

func (d draw) lasting(lo, hi time.Duration) time.Duration {
	return time.Duration(d.spread(float64(lo), float64(hi))).Truncate(time.Second)
}

func pick[T any](d draw, list []T) T { return list[d.IntN(len(list))] }

// randomNames 服务名：一眼分得开、谁都不是谁的一部分（通知里靠名字认是谁的）
var randomNames = []string{"alder", "birch", "cedar", "dahlia", "elm", "fern", "ginkgo", "hazel", "iris", "juniper", "kapok", "laurel"}

var randomSpaces = []string{"shop", "web", "ops", "data"}

// newRandomPlan 种子 → 剧本
func newRandomPlan(seed uint64) *randomPlan {
	if seed > lastMoreSeed {
		return newClaimPlan(seed)
	}
	if seed > lastPlainSeed {
		return newMorePlan(seed)
	}
	d := draw{rand.New(rand.NewPCG(seed, 165))}
	plan := &randomPlan{seed: seed, quiet: steadyStep, opens: math.Floor(d.between(0, 7*24)*60) / 60, lasts: time.Duration(6+d.IntN(7)) * time.Hour, nodes: 2 + d.IntN(5)}
	plan.drawApps(d, 3+d.IntN(10))
	if d.chance(0.5) {
		plan.crons = append(plan.crons, randomCron{name: "backup", every: pick(d, []int{1, 2, 4}), takes: d.lasting(20*time.Second, 10*time.Minute)})
	}
	plan.drawEvents(d)
	return plan
}

// drawApps 分四层，上层调用下层：最上层直接接请求，下面的主要是上游调过来的
func (plan *randomPlan) drawApps(d draw, n int) {
	layers := make([]int, n)
	for i := range layers {
		layers[i] = d.IntN(4)
	}
	layers[0] = 0
	slices.Sort(layers)
	for i := range n {
		a := randomApp{ns: pick(d, randomSpaces), name: randomNames[i], want: pick(d, []int{1, 1, 2, 2, 3, 3, 4, 5}), swing: d.between(0, 0.9), waits: d.chance(0.5),
			medianMs: d.spread(4, 400), spread: d.between(0.25, 0.9), startup: d.lasting(4*time.Second, 4*time.Minute), failing: pick(d, []float64{0, 0.0005, 0.001, 0.002})}
		if d.chance(0.06) { // 本来就慢的：出报表、等模型回话
			a.medianMs = d.spread(800, 6000)
		}
		if a.stateful = d.chance(0.12); !a.stateful && a.want == 1 {
			a.recreate = d.chance(0.3)
		}
		if layers[i] == 0 {
			a.direct = d.spread(1.0/60, 200)
			if d.chance(0.6) {
				a.host = a.name + ".example.com"
			}
			a.office = d.chance(0.1)
		} else if d.chance(0.25) {
			a.direct = d.spread(1.0/60, 20)
		}
		if d.chance(0.1) {
			a.chatty = d.spread(0.02, 1)
		}
		if d.chance(0.15) {
			a.batch = &randomBatch{hour: math.Floor(d.between(0, 24)*4) / 4, lasts: d.lasting(5*time.Minute, time.Hour), slower: d.between(1, 3), busier: pick(d, []float64{1, 1, 2, 4})}
		}
		plan.apps = append(plan.apps, a)
	}
	defer func() { // 请求少的才可能平时就有百分之几失败：一秒几十个的服务不会一直这样放着
		for i := range plan.apps {
			if a := &plan.apps[i]; plan.load(a.name) < 1 && d.chance(0.2) {
				a.failing = d.spread(0.005, 0.03)
			}
		}
	}()
	for i := range plan.apps { // 每个不在最上层的至少有一个上游；最上层的再随便多调几个
		if layers[i] == 0 {
			continue
		}
		up := make([]int, 0, n)
		for j := range i {
			if layers[j] < layers[i] {
				up = append(up, j)
			}
		}
		d.Shuffle(len(up), func(x, y int) { up[x], up[y] = up[y], up[x] })
		for _, j := range up[:min(1+d.IntN(2), len(up))] {
			plan.apps[j].calls = append(plan.apps[j].calls, randomCall{to: plan.apps[i].name, share: math.Round(d.spread(0.1, 1.5)*20) / 20})
		}
	}
	for i := n - 1; i >= 0; i-- { // 从最底层往上：等着下游回话的，自己的耗时里本来就含着下游的
		a := &plan.apps[i]
		slices.SortFunc(a.calls, func(a, b randomCall) int { return cmp.Compare(a.to, b.to) })
		for _, c := range a.calls {
			if a.waits {
				a.medianMs += min(c.share, 1) * plan.app(c.to).medianMs
			}
		}
	}
}

// clock 平时的样子里跟着钟点走的那一份：只有白天用的到了晚上没有，批处理那一段多几倍
func (a *randomApp) clock(now time.Time) float64 {
	times := 1.0
	if a.office { // 早上八点起半小时里来齐，晚上八点前半小时里走完
		hour := float64(now.Hour()) + float64(now.Minute())/60
		times = min(max(min(hour-8, 20-hour)*2, 0), 1)
	}
	if a.batch.on(now) {
		times *= a.batch.busier
	}
	return times
}

// usualLoad 没有任何事的话此刻每秒该来几个（没算一天的起伏）
func (plan *randomPlan) usualLoad(name string, now time.Time) float64 {
	a := plan.app(name)
	total := a.direct * a.clock(now)
	for _, up := range plan.apps {
		for _, c := range up.calls {
			if c.to == name {
				total += c.share * plan.usualLoad(up.name, now)
			}
		}
	}
	return total
}

// load 平时每秒几个请求：自己直接收到的，加上各上游调过来的
func (plan *randomPlan) load(name string) float64 {
	total := plan.app(name).direct
	for _, a := range plan.apps {
		for _, c := range a.calls {
			if c.to == name {
				total += c.share * plan.load(a.name)
			}
		}
	}
	return total
}

// callers 直接、间接调用它的
func (plan *randomPlan) callers(name string) []string {
	var found []string
	for _, a := range plan.apps {
		if slices.ContainsFunc(a.calls, func(c randomCall) bool { return c.to == name }) {
			found = append(append(found, a.name), plan.callers(a.name)...)
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// callees 它直接、间接调用的
func (plan *randomPlan) callees(name string) []string {
	var found []string
	if a := plan.app(name); a != nil {
		for _, c := range a.calls {
			found = append(append(found, c.to), plan.callees(c.to)...)
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}
