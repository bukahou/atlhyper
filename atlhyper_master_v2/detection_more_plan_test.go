package atlhyper_master_v2

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
)

// 10001 号起的剧本：放前一万个里没有的几类事，按号轮着来，一类一套抽法（detection_more_*_test.go）。
// 前一万个的抽法与随机数的次序不动，放出来逐字不变

const lastPlainSeed = 10000

// 几类事
const (
	themeMix     = "请求的构成会变"
	themeOps     = "几样运维动作赶在一起"
	themeTwo     = "两个集群同时出事"
	themeMemory  = "内存"
	themeCascade = "一层层拖垮"
	themePeople  = "人的动作"
	themeData    = "数据本身不好"
)

// moreThemes 按号轮着来；内存、运维放的时候不长，与两个集群各占一份
var moreThemes = []string{themeMix, themeOps, themeMemory, themeCascade, themePeople, themeData, themeMix, themeTwo, themeMemory, themeCascade, themePeople, themeData}

// moreSetup 整个剧本的
type moreSetup struct {
	theme string
	// west 另一个集群有几台节点（接着这个集群的编号）；0 = 只有一个集群
	west int
	// skew 集群的时钟比主控快多少；sampled 链路一直只采几成（0 = 全采）
	skew    time.Duration
	sampled float64
}

func (s moreSetup) words() string {
	if s.theme == "" {
		return ""
	}
	parts := []string{"  " + s.theme}
	if s.west > 0 {
		parts = append(parts, fmt.Sprintf("另一个集群 %d 台节点", s.west))
	}
	if s.skew != 0 {
		parts = append(parts, fmt.Sprintf("集群的时钟快 %.1f 分钟", s.skew.Minutes()))
	}
	if s.sampled > 0 {
		parts = append(parts, fmt.Sprintf("链路一直只采 %.0f%%", s.sampled*100))
	}
	return strings.Join(parts, "，") + "\n"
}

// moreTraits 一个服务的
type moreTraits struct {
	west, daemon bool
	ops          []randomOp
	memory       *randomMemory
}

func (t moreTraits) words() (text string) {
	if t.west {
		text += " 在另一个集群"
	}
	if t.daemon {
		text += " DaemonSet"
	}
	for _, op := range t.ops {
		text += fmt.Sprintf(" [%s 占 %.2g%% 中位 %.0fms 平时失败 %.2g%%]", op.name, op.share*100, op.medianMs, op.failing*100)
	}
	return text + t.memory.words()
}

// moreDetails 一件事的
type moreDetails struct {
	op string // 哪个接口
	// chain 一层层拖垮的几件是同一条链；first 链里最底下那一件
	chain int
	first bool
	then  string        // 认作新的平时之后怎样
	turns time.Duration // 从平时放完起什么时候那样
	fills time.Duration // 内存最快的那个副本从开始漏到上限要多久
}

func (e moreDetails) words() (parts []string) {
	if e.op != "" {
		parts = append(parts, "接口 "+e.op)
	}
	if e.fills > 0 {
		parts = append(parts, "漏满要 "+spanText(e.fills))
	}
	if e.chain > 0 {
		parts = append(parts, "同一条链")
	}
	if e.then != "" {
		parts = append(parts, fmt.Sprintf("%s 认作新的平时，%s %s", spanText(e.turns-acceptedRest), spanText(e.turns), e.then))
	}
	return parts
}

// newMorePlan 10001 号起的剧本
func newMorePlan(seed uint64) *randomPlan {
	d := draw{rand.New(rand.NewPCG(seed, 173))}
	plan := &randomPlan{seed: seed, opens: math.Floor(d.between(0, 7*24)*60) / 60, lasts: time.Duration(6+d.IntN(5)) * time.Hour, nodes: 3 + d.IntN(4)}
	plan.theme = moreThemes[(seed-lastPlainSeed-1)%uint64(len(moreThemes))]
	plan.drawApps(d, 4+d.IntN(6))
	map[string]func(draw){themeMix: plan.drawMix, themeOps: plan.drawOps, themeTwo: plan.drawTwo, themeMemory: plan.drawMemory, themeCascade: plan.drawCascade, themePeople: plan.drawPeople, themeData: plan.drawData}[plan.theme](d)
	slices.SortStableFunc(plan.events, func(a, b randomEvent) int { return int(a.at/time.Second - b.at/time.Second) })
	return plan
}

// put 排一件事进去：与已经排的撞了、放不下的不排
func (plan *randomPlan) put(e randomEvent) bool {
	if e.at < 5*time.Minute || slices.ContainsFunc(plan.events, func(o randomEvent) bool { return e.clashes(o, plan) }) {
		return false
	}
	plan.events = append(plan.events, e)
	return true
}

// some 从这几种里抽着排几件平常的事，与前一万个同一套抽法；fits 不为 nil 时只要它点头的
func (plan *randomPlan) some(d draw, want int, kinds []weighted, fits func(e randomEvent) bool) {
	for tries := 0; want > 0 && tries < 80; tries++ {
		e := randomEvent{kind: drawKind(d, kinds), at: time.Duration(d.between(float64(5*time.Minute), float64(plan.lasts-100*time.Minute))).Truncate(10 * time.Second)}
		if plan.fillIn(d, &e) && (fits == nil || fits(e)) && plan.put(e) {
			want--
		}
	}
}

// uncalled 谁也不调用的服务里随便一个；没有返回 nil
func (plan *randomPlan) uncalled(d draw) *randomApp {
	var list []*randomApp
	for i := range plan.apps {
		if a := &plan.apps[i]; len(plan.callers(a.name)) == 0 && !a.daemon && a.direct > 0 {
			list = append(list, a)
		}
	}
	if len(list) == 0 {
		return nil
	}
	return pick(d, list)
}

// window 一件事从什么时候到什么时候，修好之后留够看它恢复的时间
func (plan *randomPlan) window(d draw, shortest, longest time.Duration) (at, lasts time.Duration) {
	lasts = d.lasting(shortest, longest)
	last := plan.lasts - lasts - 90*time.Minute
	return time.Duration(d.between(float64(10*time.Minute), float64(max(last, 11*time.Minute)))).Truncate(10 * time.Second), lasts
}
