package baseline

import (
	"context"
	"math"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

const keptService = "shop/service/checkout"

// keptPlay 一个服务的错误率：半分钟一个点；open 说事件从什么时候开着、开到什么时候，since 真的坏起的时刻
type keptPlay struct {
	t     *testing.T
	m     *StateManager
	now   time.Time
	since time.Time // 零 = 没有开着的事件
}

func newKeptPlay(t *testing.T, repo *fakeBaselineRepo) *keptPlay {
	return &keptPlay{t: t, m: NewStateManager(repo), now: time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)}
}

func (p *keptPlay) run(d time.Duration, metric string, value float64) (last *aiops.AnomalyResult) {
	for range int(d / (30 * time.Second)) {
		p.now = p.now.Add(30 * time.Second)
		p.m.SetTroubled("c1", func(key string) (time.Time, bool) { return p.since, !p.since.IsZero() && key == keptService })
		for _, r := range p.m.UpdateAt("c1", []aiops.MetricDataPoint{{EntityKey: keptService, MetricName: metric, Value: value}}, p.now) {
			last = r
		}
	}
	return last
}

// usual 给人看的平时
func (p *keptPlay) usual() *aiops.BaselineState {
	p.t.Helper()
	b := p.m.GetStates("c1", keptService)
	if len(b.States) != 1 {
		p.t.Fatalf("%d 条基线", len(b.States))
	}
	return b.States[0]
}

func (p *keptPlay) wantUsual(what string, ema float64) {
	p.t.Helper()
	if got := p.usual().EMA; math.Abs(got-ema) > 0.3*ema {
		p.t.Errorf("%s：平时 %.4f，该在 %.4f 上下", what, got, ema)
	}
}

// 坏了四十分钟：看出来、开事件晚了十分钟，平时仍是坏起之前的；好了之后接着用它，马上再坏、两小时后再坏都写得出真的平时
func TestKeeper_TroubleIsNotUsual(t *testing.T) {
	p := newKeptPlay(t, newFakeBaselineRepo())
	p.run(3*time.Hour, aiops.MetricAPMErrorRate, 0.002)
	broke := p.now
	p.run(10*time.Minute, aiops.MetricAPMErrorRate, 0.3)
	p.since = broke
	if last := p.run(30*time.Minute, aiops.MetricAPMErrorRate, 0.3); math.Abs(last.Baseline-0.002) > 0.001 {
		t.Errorf("判定里写的平时 %.4f", last.Baseline)
	}
	p.wantUsual("坏着的时候", 0.002)

	p.since = time.Time{}
	p.run(5*time.Minute, aiops.MetricAPMErrorRate, 0.12) // 刚好，窗口里还有坏的
	p.wantUsual("窗口里还有坏的", 0.002)
	p.run(5*time.Minute, aiops.MetricAPMErrorRate, 0.002)
	p.wantUsual("好了", 0.002)
	if quick := p.run(time.Minute, aiops.MetricAPMErrorRate, 0.09); math.Abs(quick.Baseline-0.002) > 0.001 {
		t.Errorf("好了五分钟又坏：写的平时 %.4f", quick.Baseline)
	}
	p.run(3*time.Hour, aiops.MetricAPMErrorRate, 0.002)
	if k := p.m.keepers[baselineKey{aiops.EntityRef{ClusterID: "c1", EntityKey: keptService}, aiops.MetricAPMErrorRate}]; k.clean != nil {
		t.Errorf("检测用的那一份回来了就不用再留：%+v", k)
	}
	again := p.run(time.Minute, aiops.MetricAPMErrorRate, 0.05)
	if !again.IsAnomaly || math.Abs(again.Baseline-0.002) > 0.002 {
		t.Errorf("又坏了：%+v", again)
	}
}

// 好了以后一直停在新的水平：一小时后按新的样子算；人点了「就当新的平时」的马上算
func TestKeeper_NewLevelIsLearned(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		p := newKeptPlay(t, newFakeBaselineRepo())
		p.run(3*time.Hour, aiops.MetricAPMP99Latency, 200)
		p.since = p.now
		p.run(26*time.Hour, aiops.MetricAPMP99Latency, 600)
		p.wantUsual("事件还开着", 200)
		p.since = time.Time{}
		if accepted {
			p.m.KeepLearned("c1", keptService)
			p.wantUsual("认下了", 600)
			continue
		}
		p.run(30*time.Minute, aiops.MetricAPMP99Latency, 600)
		p.wantUsual("刚收掉，还说不准", 200)
		p.run(40*time.Minute, aiops.MetricAPMP99Latency, 600)
		p.wantUsual("一直停在那里", 600)
		p.run(30*time.Hour, aiops.MetricAPMP99Latency, 600)
		p.wantUsual("之后照旧", 600)
	}
}

// 事件开着、这一项自己没坏（误报、坏的是别的）：范围以内的照学，平时不冻住
func TestKeeper_OtherMetricKeepsLearning(t *testing.T) {
	p := newKeptPlay(t, newFakeBaselineRepo())
	p.run(3*time.Hour, aiops.MetricRuntimeGoroutines, 100)
	p.since = p.now
	level := 100.0
	for range 40 { // 二十小时里慢慢涨到一倍半
		level += 1.25
		p.run(30*time.Minute, aiops.MetricRuntimeGoroutines, level)
	}
	p.wantUsual("事件开着的二十小时", 150)
}

// 主控重启：留着的平时存在库里，接着用；没有记过的旧库照学到的来，好了以后随着正常的数两三个小时回来
func TestKeeper_RestartAndOldDatabase(t *testing.T) {
	repo := newFakeBaselineRepo()
	p := newKeptPlay(t, repo)
	p.run(3*time.Hour, aiops.MetricAPMErrorRate, 0.002)
	p.since = p.now
	p.run(40*time.Minute, aiops.MetricAPMErrorRate, 0.3)
	if err := p.m.FlushToDB(context.Background()); err != nil {
		t.Fatal(err)
	}
	restarted := newKeptPlay(t, repo)
	restarted.now, restarted.since = p.now, p.since
	if err := restarted.m.LoadFromDB(context.Background()); err != nil {
		t.Fatal(err)
	}
	restarted.run(20*time.Minute, aiops.MetricAPMErrorRate, 0.3)
	restarted.wantUsual("重启之后", 0.002)

	for _, row := range repo.rows {
		row.Clean = nil
	}
	old := newKeptPlay(t, repo)
	old.now = p.now
	if err := old.m.LoadFromDB(context.Background()); err != nil {
		t.Fatal(err)
	}
	if old.usual().EMA < 0.1 {
		t.Fatal("前提：库里存着的是学坏了的")
	}
	old.run(3*time.Hour, aiops.MetricAPMErrorRate, 0.002)
	old.wantUsual("三小时之后", 0.002)
}
