package releasecompare_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/releasecompare"
)

// 发布前先放 40 分钟（前面那一段有数可比）
const shipped = 40

// shipOne 第 40 分钟发一版，各在发布后几分钟看
func shipOne(t *testing.T, a *playApp) *play {
	p := newPlay(t, a)
	p.until(shipped-1).ship("v1", a.name)
	return p
}

func TestWatcher_Slower(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped, 9999))
	p.want(shipped+6, "1 | watching @6")
	p.want(shipped+17, "1 | still_worse/slower checkout !")
	p.want(shipped+40, "1 | still_worse/slower checkout !")
	if n := len(p.asked); n != 4 {
		t.Errorf("变差了的多查一次发布前最后几分钟，一共 4 次：%d 次 %v", n, p.asked)
	}
}

func TestWatcher_MoreErrors(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").fails(shipped, 9999))
	p.want(shipped+40, "1 | still_worse/errors checkout !")
}

func TestWatcher_BothErrorsFirst(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").fails(shipped, 9999).slow(shipped, 9999))
	p.want(shipped+40, "1 | still_worse/errors checkout; still_worse/slower checkout !")
}

func TestWatcher_Same(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout"))
	p.want(shipped+12, "1 | watching @12")
	p.want(shipped+20, "1 | fine_so_far @15")
	p.want(shipped+32, "1 | fine")
	p.want(shipped+300, "1 | fine")
	if n := len(p.asked); n != 3 {
		t.Errorf("定下来之后不再查：%d 次", n)
	}
}

func TestWatcher_TooFewRequests(t *testing.T) {
	t.Parallel()
	a := app("checkout").slow(shipped, 9999)
	a.perMin = steady(.6)
	p := shipOne(t, a)
	p.want(shipped+20, "1 | watching @20") // 先看的那一次不够数：等满 30 分钟再说
	p.want(shipped+40, "1 | few_samples")
	b := app("cart")
	b.perMin = between(shipped, 9999, 0, 20)
	shipOne(t, b).want(shipped+40, "1 | no_requests")
}

func TestWatcher_NoUsualToCompare(t *testing.T) {
	t.Parallel()
	a := app("checkout").slow(shipped, 9999)
	a.usual = func(int) []model.ServiceMetricRange {
		return []model.ServiceMetricRange{{Metric: "apm_error_rate", High: 1, Learning: true}, {Metric: aiops.MetricAPMP99Latency, High: 200, Learning: true}}
	}
	shipOne(t, a).want(shipped+40, "1 | no_baseline")
}

// 变慢二十分钟后自己好了：写变慢过、已经好了，不再是黄的；好了之后又有别的动静不再改口
func TestWatcher_RecoversByItself(t *testing.T) {
	t.Parallel()
	a := app("checkout").slow(shipped, shipped+20)
	p := shipOne(t, a)
	p.want(shipped+18, "1 | still_worse/slower checkout !")
	p.want(shipped+37, "1 | recovered/slower checkout")
	a.ms = between(shipped+60, 9999, 150, 40)
	p.want(shipped+90, "1 | recovered/slower checkout")
}

// 刚换版那一两分钟错了几个：满 15 分钟时已经过去了
func TestWatcher_BlipWhileSwitching(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").fails(shipped, shipped+2))
	p.want(shipped+20, "1 | recovered/errors checkout")
}

// 变慢之后没什么请求了：说不出好没好，不一直黄着
func TestWatcher_WorseThenQuiet(t *testing.T) {
	t.Parallel()
	a := app("checkout").slow(shipped, 9999)
	a.perMin = between(shipped+32, 9999, .5, 20)
	shipOne(t, a).want(shipped+60, "1 | unclear/slower checkout")
}

// 十分钟内连发两版，第二版才坏：不算到第一版头上
func TestWatcher_TwoInTenMinutes(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped+8, 9999))
	p.until(shipped+7).ship("v2", "checkout")
	p.want(shipped+12, "1 | watching @4", "1 | replaced @8")
	p.want(shipped+45, "1 | still_worse/slower checkout !", "1 | replaced @8")
}

// 同一次同步里几十秒内出了两个版本：当一次看，两条写同一句
func TestWatcher_TwoWithinAMinute(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped, 9999))
	p.until(shipped).ship("v2", "checkout")
	p.want(shipped+40, "1 | still_worse/slower checkout !", "1 | still_worse/slower checkout !")
}

// 发坏了再退回去：回退还没看出来之前，坏的那一版照旧写着；好了之后写变慢过、已经好了，退回去的那一次写之前就在变慢、之后好了
func TestWatcher_RollBack(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped, shipped+22))
	p.until(shipped+21).ship("v0", "checkout")
	p.want(shipped+24, "1 | watching @2", "1 | still_worse/slower checkout !")
	p.want(shipped+60, "1 | already_recovered/slower checkout", "1 | recovered/slower checkout")
}

// 一次同步带 12 个服务、其中 2 个变慢：点名那两个；同一分钟的合用同一组查询，一次只有一条在查
func TestWatcher_TwelveInOneSync(t *testing.T) {
	t.Parallel()
	apps, names := []*playApp{}, []string{}
	for i := range 12 {
		a := app(fmt.Sprintf("svc-%02d", i+1))
		if i == 2 || i == 6 {
			a.slow(shipped, 9999)
		}
		apps, names = append(apps, a), append(names, a.name)
	}
	p := newPlay(t, apps...)
	p.until(shipped-1).ship("v1", names...)
	p.want(shipped+5, "12 | watching @5")
	p.want(shipped+40, "12 | still_worse/slower x2 svc-03,svc-07 !")
	if len(p.asked) != 4 || p.atOnce != 1 {
		t.Errorf("查了 %d 次、最多同时 %d 条", len(p.asked), p.atOnce)
	}
}

// 变差的太多：写头几个，其余写个数
func TestWatcher_ManyWorse(t *testing.T) {
	t.Parallel()
	apps, names := []*playApp{}, []string{}
	for i := range 6 {
		a := app(fmt.Sprintf("svc-%02d", i+1)).slow(shipped, 9999)
		apps, names = append(apps, a), append(names, a.name)
	}
	p := newPlay(t, apps...)
	p.until(shipped-1).ship("v1", names...)
	p.want(shipped+40, "6 | still_worse/slower svc-01,svc-02,svc-03 +3 !")
}

// 十二个服务一分钟发一个：同时只有一条在查，每分钟最多查几条
func TestWatcher_QueriesStayFew(t *testing.T) {
	t.Parallel()
	apps := []*playApp{}
	for i := range 12 {
		apps = append(apps, app(fmt.Sprintf("svc-%02d", i+1)))
	}
	p := newPlay(t, apps...)
	most := 0
	for m := 1; m <= shipped+60; m++ {
		if i := m - shipped; i >= 0 && i < 12 {
			p.ship("v1", apps[i].name)
		}
		before := len(p.asked)
		p.until(m)
		most = max(most, len(p.asked)-before)
	}
	if len(p.asked) != 36 || p.atOnce != 1 || most > releasecompare.MaxQueriesPerRound {
		t.Errorf("共 %d 次、同时 %d 条、一分钟最多 %d 条", len(p.asked), p.atOnce, most)
	}
}

// 发布后主控重启、停了一阵：起来接着看，结果一样
func TestWatcher_MasterRestarts(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped, 9999))
	p.until(shipped + 5)
	p.stopped = func(m int) bool { return m > shipped+5 && m < shipped+50 }
	p.until(shipped + 49)
	p.restart()
	p.want(shipped+52, "1 | still_worse/slower checkout !")
}

// 那一刻查失败：先写没查到（不写没有变差），之后补上；一直查不到的一直写没查到，过了几个小时不再试
func TestWatcher_QueryFails(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped, 9999))
	p.down = func(m int) bool { return m < shipped+70 }
	p.want(shipped+20, "1 | watching @20")
	p.want(shipped+40, "1 | unread")
	if n := len(p.asked); n > 8 {
		t.Errorf("查不到时一次比一次隔得久：24 分钟里试了 %d 次", n)
	}
	p.want(shipped+90, "1 | still_worse/slower checkout !")

	never := shipOne(t, app("cart"))
	never.down = func(int) bool { return true }
	never.want(shipped+400, "1 | unread")
	tried := len(never.asked)
	never.want(shipped+600, "1 | unread")
	if len(never.asked) != tried {
		t.Errorf("过了几个小时还在试：%d → %d", tried, len(never.asked))
	}
}

// 主控的钟比集群快五分半：按集群的时刻等够了再查，不拿还没过完的一段下结论
func TestWatcher_ClocksDiffer(t *testing.T) {
	t.Parallel()
	p := shipOne(t, app("checkout").slow(shipped+11, 9999))
	p.ahead = 5*time.Minute + 30*time.Second
	if p.until(shipped + 12); len(p.asked) != 0 {
		t.Errorf("集群那边才过了 12 分钟就查了：%v", p.asked)
	}
	p.want(shipped+40, "1 | still_worse/slower checkout !")
}

// Station 取不到新的服务统计、给的还是好几分钟前的：不拿它改口，等有新的
func TestWatcher_StaleStats(t *testing.T) {
	t.Parallel()
	a := app("checkout").slow(shipped, 9999)
	a.perMin = between(shipped+4, shipped+20, .1, 20) // 旧的那一份里请求很少
	p := shipOne(t, a)
	p.stuck = shipped + 20
	p.want(shipped+40, "1 | still_worse/slower checkout !")
}

// 没有链路的工作负载、以前的发布、别的种类：不写这一句
func TestWatcher_NothingToSay(t *testing.T) {
	t.Parallel()
	a := app("db")
	a.untraced = true
	p := shipOne(t, a)
	p.want(shipped+3, "-")
	p.want(shipped+40, "-")
	if len(p.asked) != 0 {
		t.Errorf("看不到请求的不查：%v", p.asked)
	}
	old := database.ChangeEvent{ID: "old", ClusterID: playCluster, At: p.now(), Kind: "rollout", EntityKey: "shop/deployment/cart", Detail: "{}", Source: "k8s", Origin: "argocd"}
	if err := p.db.ChangeEvents.InsertBatch(context.Background(), []database.ChangeEvent{old}); err != nil {
		t.Fatal(err)
	}
	p.want(shipped+42, "-", "-")
}
