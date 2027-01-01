package releasecompare

import (
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// settledFrom 换完之后那一段：发布后第几分钟起，到 to 为止
func settledFrom(minute, to int, requests int64, errorPct, p95, p99 float64) *model.ReleaseWindow {
	w := win(to, requests, errorPct, p95, p99)
	from, _ := time.Parse(time.RFC3339, w.From)
	w.From = from.Add(time.Duration(minute) * time.Minute).Format(time.RFC3339)
	return w
}

// 整个发布后与换完之后 → 判成什么；只有整个看着变差的才查换完之后
func TestJudgeCompare_Settled(t *testing.T) {
	p99 := func(high float64) map[string]model.ReleaseUsualRange {
		return map[string]model.ReleaseUsualRange{"errorPct": {Metric: "errorPct", High: 1}, "p99Ms": {Metric: "p99Ms", High: high}}
	}
	calm := win(30, 600, .1, 60, 120)
	few := win(30, 60, 0, 60, 120)
	for name, c := range map[string]struct {
		high                    float64
		before, after, settled  *model.ReleaseWindow
		status                  string
		reads                   int
		errorsBlip, slowBlip    bool
		minutes, requests, fail int64
	}{
		"单副本换版，慢的 5 个全在换版后一分钟上下": {41.29, win(30, 302, 0, 30.9, 32), win(17, 238, 0, 28.1, 131.6), settledFrom(3, 17, 180, 0, 27.6, 28.6), model.ReleaseVerdictBlip, 1, false, true, 3, 58, 0},
		"换版时失败了几个，之后没有":          {200, calm, win(30, 600, 2, 60, 120), settledFrom(4, 30, 520, 0, 60, 120), model.ReleaseVerdictBlip, 1, true, false, 4, 80, 12},
		"换版时又错又慢，之后都没有":          {200, calm, win(30, 600, 2, 90, 450), settledFrom(4, 30, 520, 0, 60, 120), model.ReleaseVerdictBlip, 1, true, true, 4, 80, 12},
		"换完之后还慢":                 {200, calm, win(30, 600, .1, 225, 450), settledFrom(4, 30, 520, .1, 225, 450), model.ReleaseVerdictWorse, 1, false, false, 4, 80, 0},
		"换版时错过，换完之后变慢了":          {200, calm, win(30, 600, 2, 225, 450), settledFrom(4, 30, 520, 0, 225, 450), model.ReleaseVerdictWorse, 1, true, false, 4, 80, 12},
		"换完之后只剩十几个请求":            {200, calm, win(30, 600, 0, 225, 450), settledFrom(29, 30, 20, 0, 225, 450), model.ReleaseVerdictFewSamples, 1, false, false, 29, 580, 0},
		"没看着变差：不查":               {200, calm, calm, nil, model.ReleaseVerdictNormal, 0, false, false, 0, 0, 0},

		"几十个请求里碰巧两个特别慢":     {200, few, win(30, 60, 0, 70, 900), settledFrom(4, 30, 50, 0, 70, 900), model.ReleaseVerdictNormal, 1, false, false, 4, 10, 0},
		"碰巧慢的，换完之后也不剩几个请求":  {200, few, win(30, 40, 0, 70, 900), settledFrom(10, 30, 25, 0, 70, 900), model.ReleaseVerdictNormal, 1, false, false, 10, 15, 0},
		"几十个请求都慢了":          {200, few, win(30, 60, 0, 150, 300), settledFrom(4, 30, 50, 0, 150, 300), model.ReleaseVerdictWorse, 1, false, false, 4, 10, 0},
		"两百多个请求，P95 也高了":    {200, few, win(30, 250, 0, 90, 300), settledFrom(4, 30, 220, 0, 90, 300), model.ReleaseVerdictWorse, 1, false, false, 4, 30, 0},
		"两百多个请求，只有三个慢的":     {200, few, win(30, 250, 0, 62, 900), settledFrom(4, 30, 220, 0, 62, 900), model.ReleaseVerdictNormal, 1, false, false, 4, 30, 0},
		"四百多个请求，P95 没动":     {200, calm, win(30, 480, 0, 62, 900), settledFrom(4, 30, 410, 0, 62, 900), model.ReleaseVerdictWorse, 1, false, false, 4, 70, 0},
		"换完之后六十个请求里失败两个":    {200, few, win(30, 60, 3.33, 60, 120), settledFrom(4, 30, 50, 4, 60, 120), model.ReleaseVerdictNormal, 1, false, false, 4, 10, 0},
		"换完之后六十个请求里失败三个":    {200, few, win(30, 60, 5, 60, 120), settledFrom(4, 30, 50, 6, 60, 120), model.ReleaseVerdictWorse, 1, false, false, 4, 10, 0},
		"发布前没有请求，两百多个慢了一成的": {200, win(30, 0, 0, 0, 0), win(30, 250, 0, 260, 300), settledFrom(4, 30, 220, 0, 260, 300), model.ReleaseVerdictWorse, 1, false, false, 4, 30, 0},
	} {
		t.Run(name, func(t *testing.T) {
			reads := 0
			for _, w := range []*model.ReleaseWindow{c.before, c.after, c.settled} {
				if w != nil {
					w.Failed = int64(float64(w.Requests)*w.ErrorPct/100 + .5)
				}
			}
			got := &model.ReleaseCompare{Before: c.before, After: c.after}
			if err := judgeCompare(got, p99(c.high), true, extraReads{lately: func() (*model.ReleaseWindow, error) { return win(5, 20, 0, 60, 120), nil }, settled: func() (*model.ReleaseWindow, error) { reads++; return c.settled, nil }}); err != nil {
				t.Fatal(err)
			}
			if got.Verdict.Status != c.status || reads != c.reads {
				t.Fatalf("判成 %s（%+v）、查换完之后 %d 次；要 %s、%d 次", got.Verdict.Status, got.Verdict.Metrics, reads, c.status, c.reads)
			}
			if m := got.Verdict.Metrics; len(m) == 2 && (m[0].Blip != c.errorsBlip || m[1].Blip != c.slowBlip) {
				t.Errorf("只在换版时的：%+v", m)
			}
			for _, m := range got.Verdict.Metrics {
				if m.ByChance != (m.After > m.High && !m.Worse && c.status == model.ReleaseVerdictNormal) {
					t.Errorf("碰巧高过的要标出来：%+v", m)
				}
			}
			if s := got.Switching; s != nil && *s != (model.ReleaseSwitching{Minutes: int(c.minutes), Requests: c.requests, Failed: c.fail}) {
				t.Errorf("换版那几分钟：%+v", *s)
			}
		})
	}
	// 发布前就慢着，换版时更慢，换完回到原来那么慢：仍写发布前就在变慢，不写这次发布变差
	was := &model.ReleaseCompare{Before: win(30, 600, 0, 500, 1000), After: win(30, 600, 0, 900, 3200)}
	_ = judgeCompare(was, usualOfWeb, true, reading(win(5, 100, 0, 500, 1000), settledFrom(4, 30, 520, 0, 500, 1050)))
	if v := was.Verdict; v.Status != model.ReleaseVerdictAlready || !v.Metrics[1].Already || !v.Metrics[1].Blip || v.Metrics[1].Worse {
		t.Errorf("%+v", v)
	}
}

// 换完的时刻取 K8s 写在对象上的；还在换的、看不出的分开
func TestSwapOf(t *testing.T) {
	released := time.Date(2026, 3, 2, 9, 40, 0, 0, time.UTC)
	done := released.Add(6 * time.Minute)
	four := int32(4)
	deployment := func(reason string, at time.Time, updated int32, edit func(*cluster.Deployment)) *cluster.ClusterSnapshot {
		d := cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "web", Generation: 2, Replicas: four}, Status: cluster.DeploymentStatus{ObservedGeneration: 2, Replicas: four, UpdatedReplicas: updated, AvailableReplicas: four,
			Conditions: []cluster.DeploymentCondition{{Type: "Available", Status: "True", Reason: "MinimumReplicasAvailable", LastUpdateTime: released.Add(-time.Hour)}, {Type: "Progressing", Status: "True", Reason: reason, LastUpdateTime: at}}}}
		if edit != nil {
			edit(&d)
		}
		return &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{d}}
	}
	pod := func(kind string, ready time.Time) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: "web-" + ready.Format("150405"), OwnerKind: kind, OwnerName: "web"},
			Status: cluster.PodStatus{Conditions: []cluster.PodCondition{{Type: "Ready", Status: "True", LastTransitionTime: ready.Format(time.RFC3339)}}}}
	}
	stateful := func(current string, u *cluster.UpdateStrategy) *cluster.ClusterSnapshot {
		return &cluster.ClusterSnapshot{Pods: []cluster.Pod{pod("StatefulSet", released.Add(2*time.Minute)), pod("StatefulSet", done)},
			StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "web", Replicas: 2}, Spec: cluster.StatefulSetSpec{UpdateStrategy: u}, Status: cluster.StatefulSetStatus{CurrentRevision: current, UpdateRevision: "b", UpdatedReplicas: 1}}}}
	}
	daemon := func(updated int32, u *cluster.UpdateStrategy) *cluster.ClusterSnapshot {
		return &cluster.ClusterSnapshot{Pods: []cluster.Pod{pod("DaemonSet", done), pod("DaemonSet", released.Add(time.Minute))},
			DaemonSets: []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Namespace: "shop", Name: "web"}, Spec: cluster.DaemonSetSpec{UpdateStrategy: u}, Status: cluster.DaemonSetStatus{DesiredNumberScheduled: 2, UpdatedNumberScheduled: updated}}}}
	}
	one := int32(1)
	onDelete := &cluster.UpdateStrategy{Type: "OnDelete"}
	for name, c := range map[string]struct {
		snap *cluster.ClusterSnapshot
		kind string
		want swap
	}{
		"换完了":         {deployment("NewReplicaSetAvailable", done, four, nil), "deployment", swap{doneAt: done}},
		"换完之后又坏了一个副本": {deployment("NewReplicaSetAvailable", done, four, func(d *cluster.Deployment) { d.Status.AvailableReplicas = 3 }), "deployment", swap{doneAt: done}},
		"还在换":         {deployment("ReplicaSetUpdated", done, 2, nil), "deployment", swap{swapping: true}},
		"控制器还没看到，写的还是上一版": {deployment("NewReplicaSetAvailable", released.Add(-time.Hour), four, func(d *cluster.Deployment) { d.Summary.Generation = 3 }), "deployment", swap{swapping: true}},
		"都是新的，写的却是上一版的时刻": {deployment("NewReplicaSetAvailable", released.Add(-time.Hour), four, nil), "deployment", swap{}},
		"暂停着":                {deployment("DeploymentPaused", done, 1, func(d *cluster.Deployment) { d.Summary.Paused = true }), "deployment", swap{held: true}},
		"副本都换完了才暂停的":         {deployment("DeploymentPaused", done, four, func(d *cluster.Deployment) { d.Summary.Paused = true }), "deployment", swap{}},
		"StatefulSet 只放开了一个": {stateful("a", &cluster.UpdateStrategy{Type: "RollingUpdate", Partition: &one}), "statefulset", swap{held: true}},
		"旧版 Agent 不报状态":      {deployment("", done, 0, func(d *cluster.Deployment) { d.Status = cluster.DeploymentStatus{} }), "deployment", swap{}},
		"StatefulSet 换完了":    {stateful("b", nil), "statefulset", swap{doneAt: done}},
		"StatefulSet 还在换":    {stateful("a", nil), "statefulset", swap{swapping: true}},
		"StatefulSet 等人删":    {stateful("a", onDelete), "statefulset", swap{}},
		"DaemonSet 换完了":      {daemon(2, nil), "daemonset", swap{doneAt: done}},
		"DaemonSet 还在换":      {daemon(1, nil), "daemonset", swap{swapping: true}},
		"DaemonSet 等人删":      {daemon(1, onDelete), "daemonset", swap{}},
		"快照里没有它":             {&cluster.ClusterSnapshot{}, "deployment", swap{}},
	} {
		if got := swapOf(c.snap, "shop/"+c.kind+"/web", released); got != c.want {
			t.Errorf("%s：%+v，要 %+v", name, got, c.want)
		}
	}
	end := released.Add(15 * time.Minute)
	for name, c := range map[string]struct {
		s    swap
		from time.Time
	}{
		"换完再过三分钟，对齐到整分钟": {swap{doneAt: released.Add(40 * time.Second)}, released.Add(4 * time.Minute)},
		"看不出的当五分钟":       {swap{}, released.Add(5 * time.Minute)},
		"还在换：没有之后":       {swap{swapping: true}, end},
		"换完时已经到头了":       {swap{doneAt: end}, end},
	} {
		if got := c.s.span(released, end); !got.from.Equal(c.from) || !got.to.Equal(end) {
			t.Errorf("%s：从 %s 起，要 %s", name, got.from, c.from)
		}
	}
}

// 又发了一版之后，快照里写的是后一版：换完的时刻用上一次看的
func TestSwapped_RemembersBeforeNextRelease(t *testing.T) {
	at := time.Date(2026, 3, 2, 9, 40, 0, 0, time.UTC)
	snap := &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "web"}, Status: cluster.DeploymentStatus{Conditions: []cluster.DeploymentCondition{{Type: "Progressing", Reason: "NewReplicaSetAvailable", LastUpdateTime: at.Add(25 * time.Minute)}}}}}}
	r := &followedRelease{workload: "shop/deployment/web", at: at, next: &followedRelease{}}
	if got := r.swapped(snap); got != (swap{}) {
		t.Errorf("没看过的：%+v", got)
	}
	r.check.Swapping = true
	if got := r.swapped(snap); !got.swapping {
		t.Errorf("上一次看时还在换：%+v", got)
	}
	r.check = model.ReleaseCheck{RolledOutAt: "2026-03-02T09:42:00Z"}
	if got := r.swapped(snap); !got.doneAt.Equal(at.Add(2 * time.Minute)) {
		t.Errorf("上一次看到的时刻：%+v", got)
	}
}

// 后一版只在换版时变差过、之后好着：和前一版不一样了，前一版的变差不再挂着
func TestSuperseded_ByVerdict(t *testing.T) {
	for status, want := range map[string]bool{model.ReleaseVerdictWorse: true, model.ReleaseVerdictNormal: true, model.ReleaseVerdictBlip: true, model.ReleaseVerdictBetter: true,
		model.ReleaseVerdictAlready: false, model.ReleaseVerdictFewSamples: false} {
		next := &followedRelease{check: model.ReleaseCheck{Judged: true, Services: []model.CheckedService{{Namespace: "shop", Name: "web", Compare: &model.ReleaseCompare{Verdict: &model.ReleaseVerdict{Status: status}}}}}}
		if got := (&followedRelease{next: next}).superseded(serviceresolve.TracedIdentity{Namespace: "shop", Name: "web"}); got != want {
			t.Errorf("后一版 %s：%v", status, got)
		}
	}
}

// 以前存下的（没有换完之后、中位数这几项）照旧读得回来，说的不变
func TestOutcomes_StoredBefore(t *testing.T) {
	const stored = `{"judged":true,"final":true,"services":[{"namespace":"shop","name":"web","compare":{"status":"ok",
		"before":{"from":"2026-03-02T09:10:00Z","to":"2026-03-02T09:40:00Z","partial":false,"requests":302,"errorPct":0,"p95Ms":30.9,"p99Ms":32},
		"after":{"from":"2026-03-02T09:40:00Z","to":"2026-03-02T10:10:00Z","partial":false,"requests":420,"errorPct":0,"p95Ms":28.1,"p99Ms":131.6},"lately":null,
		"verdict":{"status":"worse","metrics":[{"metric":"errorPct","after":0,"high":1.5,"worse":false,"already":false},{"metric":"p99Ms","after":131.6,"high":41.29,"worse":true,"already":false}]}},"now":"recovered","recoveredAt":"2026-03-02T10:05:00Z"}]}`
	check := &model.ReleaseCheck{}
	if err := json.Unmarshal([]byte(stored), check); err != nil {
		t.Fatal(err)
	}
	it := model.ChangeItem{At: "2026-03-02T09:40:10Z", Kind: changes.KindRollout, Detail: json.RawMessage("{}"), Check: check}
	got := OutcomesOf(it, time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC))
	if len(got) != 1 || got[0].State != model.ReleaseRecovered || got[0].Switching != nil || len(got[0].Worse) != 1 || got[0].Worse[0].After != 131.6 || got[0].Worse[0].Settled != nil {
		t.Errorf("%+v", got)
	}
}

// 写给模型的话：换版时慢了多少、错了几个，换完之后是多少
func TestDescribeBlip(t *testing.T) {
	c := &model.ReleaseCompare{Before: win(30, 600, .1, 60, 120), After: win(30, 600, 2, 90, 450)}
	c.After.Failed = 12
	_ = judgeCompare(c, usualOfWeb, true, reading(win(5, 100, 0, 60, 120), settledFrom(4, 30, 520, 0, 60, 120)))
	it := model.ChangeItem{At: c.After.From, Kind: changes.KindRollout, Detail: json.RawMessage("{}"), Check: &model.ReleaseCheck{Judged: true, Final: true, Services: []model.CheckedService{{Name: "web", Compare: c}}}}
	const want = "换版时出过错（换版那 4 分钟里 80 个请求失败了 12 个，换完之后错误率 0%）、换版时慢了一下（发布后合起来到了 450 毫秒，P99 平时最多 200 毫秒，换完之后 120 毫秒），之后没有变差"
	if got := DescribeAfter(it, time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)); got != want {
		t.Errorf("%s\n要 %s", got, want)
	}
}
