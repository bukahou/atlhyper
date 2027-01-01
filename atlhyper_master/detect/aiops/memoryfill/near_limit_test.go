package memoryfill

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// nearAfter 放 lasts 这么久之后，还有哪些一直贴着上限
func nearAfter(s shape, lasts time.Duration) []aiops.MemoryNearLimit {
	t := NewTracker()
	for up := time.Duration(0); up < lasts; up += testStep {
		if ratio, ok := s(up, testStart.Add(up)); ok {
			t.Observe("c1", &cluster.ClusterSnapshot{Pods: []cluster.Pod{testPod("db-0", min(max(ratio, 0.01), 1), 1)}}, testOwners, testStart.Add(up))
		}
	}
	return t.NearLimit("c1", testStart.Add(lasts))
}

func TestNearLimit_WhichShapes(t *testing.T) {
	t.Parallel()
	flat := func(v float64) shape { return always(func(time.Duration, time.Time) float64 { return v }) }
	nightly := func(hours float64) shape { // 起来 14 小时后开始，每天一次
		return always(func(up time.Duration, _ time.Time) float64 {
			if in := math.Mod(hoursOf(up), 24) - 14; in > 0 && in < hours {
				return 0.97
			}
			return 0.4
		})
	}
	for name, c := range map[string]struct {
		shape  shape
		lasts  time.Duration
		want   bool
		rising bool
	}{
		"十七小时都在 97% 上下":     {flat(0.97), 17 * time.Hour, true, false},
		"才两个小时":             {flat(0.97), 2 * time.Hour, false, false},
		"在 95% 与 99% 之间慢慢涨": {always(func(up time.Duration, _ time.Time) float64 { return 0.955 + 0.04*hoursOf(up)/40 }), 20 * time.Hour, true, true},
		"平在九成":              {flat(0.9), 30 * time.Hour, false, false},
		"回收的锯齿顶到 97%":       {always(func(up time.Duration, _ time.Time) float64 { return 0.6 + 0.37*math.Mod(hoursOf(up), 0.5)/0.5 }), 30 * time.Hour, false, false},
		"两小时的批处理，正跑着":       {nightly(2), 15*time.Hour + 50*time.Minute, false, false},
		"批处理跑完了":            {nightly(7), 23 * time.Hour, false, false},
		"断了四小时，回来还贴着，不到三小时": {func(up time.Duration, _ time.Time) (float64, bool) {
			return 0.97, up < 6*time.Hour || up > 10*time.Hour
		}, 12 * time.Hour, false, false},
		"早就断了": {func(up time.Duration, _ time.Time) (float64, bool) { return 0.97, up < 6*time.Hour }, 9 * time.Hour, false, false},
	} {
		for seed := range uint64(3) {
			got := nearAfter(noisy(rand.New(rand.NewPCG(seed, 7)), []float64{0, 0.003, 0.006}[seed], c.shape), c.lasts)
			if (len(got) == 1) != c.want {
				t.Errorf("%s（第 %d 份）：%+v", name, seed, got)
				continue
			}
			if c.want && (got[0].Rising != c.rising || got[0].Type != "statefulset" || got[0].Namespace != "shop" || got[0].Name != "db" || got[0].Container != "db") {
				t.Errorf("%s（第 %d 份）：%+v", name, seed, got[0])
			}
		}
	}
}

// 写得出多久了、上限多少、还差多少；超过一天的也数得清；开始看的时候就这样的标出来
func TestNearLimit_Facts(t *testing.T) {
	t.Parallel()
	late := always(func(up time.Duration, _ time.Time) float64 { // 起来五小时后上去的
		return map[bool]float64{true: 0.5, false: 0.97}[up < 5*time.Hour]
	})
	got := nearAfter(late, 50*time.Hour)
	if len(got) != 1 || !got[0].Since.Equal(testStart.Add(5*time.Hour)) || got[0].AtLeast || got[0].LimitBytes != testLimit ||
		got[0].NowBytes+got[0].LeftBytes != testLimit || got[0].UsedPct != 97 {
		t.Fatalf("%+v", got)
	}

	tr := NewTracker()
	for at := time.Duration(0); at < 6*time.Hour; at += testStep { // 容器起来两天之后才开始看
		tr.Observe("c1", &cluster.ClusterSnapshot{Pods: []cluster.Pod{testPod("db-0", 0.97, 1)}}, testOwners, testStart.Add(48*time.Hour+at))
	}
	if got := tr.NearLimit("c1", testStart.Add(54*time.Hour)); len(got) != 1 || !got[0].AtLeast {
		t.Fatalf("开始看的时候就这样，要标出来：%+v", got)
	}

	// 主控重启：落库的放回去，时长接着算
	saved, err := tr.Snapshot(testStart.Add(54*time.Hour), true)
	if err != nil {
		t.Fatal(err)
	}
	back := NewTracker()
	if err := back.Restore("c1", saved["c1"]); err != nil {
		t.Fatal(err)
	}
	for at := 54*time.Hour + 5*time.Minute; at < 55*time.Hour; at += testStep {
		back.Observe("c1", &cluster.ClusterSnapshot{Pods: []cluster.Pod{testPod("db-0", 0.97, 1)}}, testOwners, testStart.Add(at))
	}
	if got := back.NearLimit("c1", testStart.Add(55*time.Hour)); len(got) != 1 || !got[0].Since.Equal(testStart.Add(48*time.Hour)) {
		t.Errorf("重启之后要接着算：%+v", got)
	}

	// 容器重启过的从头算
	restarted := testPod("db-0", 0.97, 1)
	restarted.Containers[0].RestartCount, restarted.Containers[0].LastTerminationTime = 1, testStart.Add(55*time.Hour).Format(time.RFC3339)
	back.Observe("c1", &cluster.ClusterSnapshot{Pods: []cluster.Pod{restarted}}, testOwners, testStart.Add(55*time.Hour+testStep))
	if got := back.NearLimit("c1", testStart.Add(55*time.Hour+testStep)); len(got) != 0 {
		t.Errorf("刚重启的不说：%+v", got)
	}
}

// 几个 Pod 一起的合成一条，写最近的那个；先后：在涨的、离上限近的
func TestNearLimit_MergesAndOrders(t *testing.T) {
	t.Parallel()
	owners := map[string]string{"shop/pod/db-0": "shop/statefulset/db", "shop/pod/db-1": "shop/statefulset/db", "shop/pod/api-0": "shop/deployment/api", "shop/pod/web-0": "shop/deployment/web"}
	tr, lasts := NewTracker(), 10*time.Hour
	for up := time.Duration(0); up < lasts; up += testStep {
		tr.Observe("c1", &cluster.ClusterSnapshot{Pods: []cluster.Pod{testPod("db-0", 0.96, 1), testPod("db-1", 0.98, 1),
			testPod("api-0", 0.955+0.002*hoursOf(up), 1), testPod("web-0", 0.99, 1)}}, owners, testStart.Add(up))
	}
	var said []string
	for _, n := range tr.NearLimit("c1", testStart.Add(lasts)) {
		said = append(said, n.Name+"/"+n.Pod+map[bool]string{true: " 在涨"}[n.Rising]+map[bool]string{true: " ×2"}[n.Pods == 2])
	}
	if got := strings.Join(said, "，"); got != "api/api-0 在涨，web/web-0，db/db-1 ×2" {
		t.Error(got)
	}
	if got := tr.NearLimit("c2", testStart); got != nil {
		t.Errorf("没见过的集群：%+v", got)
	}
}
