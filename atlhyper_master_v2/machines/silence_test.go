package machines

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/machines/items/itemstest"
	"AtlHyper/atlhyper_master_v2/machines/updates/updatestest"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
)

// silenceRig 时间由测试推：每一步先让说得出话的机器说一句、Station 来取一次，再判一遍
type silenceRig struct {
	t     *testing.T
	s     *Service
	repo  database.MachineRepository
	items itemstest.Memory
	now   time.Time
	ids   map[string]string
	quiet map[string]bool // 不出声的
	away  bool            // Station 不来取
}

func newSilenceRig(t *testing.T, names ...string) *silenceRig {
	t.Helper()
	r := &silenceRig{t: t, repo: openMachineRepo(t), now: time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC), ids: map[string]string{}, quiet: map[string]bool{}}
	r.restart()
	for _, name := range names {
		m, _, err := r.s.Add(t.Context(), "c1", strings.Trim(name, "?!"), strings.HasSuffix(name, "?"), NothingMore(), "alice") // 带问号的平时会关机，带叹号的从来没有装上
		if err != nil {
			t.Fatal(err)
		}
		r.ids[m.Name], r.quiet[m.Name] = m.ID, strings.HasSuffix(name, "!")
	}
	r.run(time.Minute)
	return r
}

func (r *silenceRig) restart() {
	s, err := NewMachineService(r.t.Context(), r.repo, &r.items, &updatestest.Memory{}, fakeClusters{}, func() time.Time { return r.now })
	if err != nil {
		r.t.Fatal(err)
	}
	r.s = s
}

func (r *silenceRig) run(d time.Duration) {
	r.t.Helper()
	for end := r.now.Add(d); r.now.Before(end); {
		r.now = r.now.Add(judgeEvery)
		if !r.away {
			ctx, cancel := context.WithCancel(r.t.Context())
			cancel()
			r.s.TakeBatches(ctx, "c1", 0)
			for name, id := range r.ids {
				if !r.quiet[name] {
					r.s.registry.seen(id)
				}
			}
		}
		r.s.judgeSilences(r.t.Context())
	}
	r.s.registry.saveSeen(r.t.Context())
}

func (r *silenceRig) want(when string, want ...string) {
	r.t.Helper()
	var got []string
	for _, e := range r.s.Episodes() {
		var names []string
		for _, m := range e.Silent {
			names = append(names, m.Name)
		}
		got = append(got, fmt.Sprintf("%s:%s 从%s 全部=%v", e.Lead, strings.Join(names, ","), e.Since.Format("15:04"), e.All))
	}
	if strings.Join(got, " | ") != strings.Join(want, " | ") {
		r.t.Errorf("%s：\n得到 %q\n要   %q", when, got, want)
	}
}

// 一台停了：满 5 分钟才算，从最近一次收到算起；又有声音就结束，记得一共多久
func TestSilence_One(t *testing.T) {
	r := newSilenceRig(t, "a", "b", "never!") // 从来没有送来过的不算没有声音
	r.want("都好好的")
	r.quiet["a"] = true
	r.run(SilentAfter - 10*time.Second)
	r.want("还没到 5 分钟")
	r.run(20 * time.Second)
	r.want("到了", "a:a 从03:01 全部=false")
	r.run(time.Hour)
	r.restart()
	r.want("重启之后还记得", "a:a 从03:01 全部=false")
	r.quiet["a"] = false
	r.run(20 * time.Second)
	r.want("又有声音了")
	list, err := r.s.Silences(t.Context(), r.ids["a"], 9)
	if err != nil || len(list) != 1 || list[0].EndedAt == nil || list[0].EndedAt.Sub(list[0].StartedAt).Round(time.Minute) != 65*time.Minute {
		t.Errorf("记下的 %+v %v", list, err)
	}
}

// 差不多同时停的几台是一起的；隔了一阵才停的另算；都停了要说得出是全部
func TestSilence_Together(t *testing.T) {
	r := newSilenceRig(t, "a", "b", "c", "d")
	r.quiet["b"] = true
	r.run(time.Minute)
	r.quiet["a"] = true
	r.run(4*time.Minute + 20*time.Second)
	r.want("前后差一分钟", "b:a,b 从03:01 全部=false")
	r.quiet["c"] = true
	r.run(6 * time.Minute)
	r.want("隔了几分钟的另算", "b:a,b 从03:01 全部=false | c:c 从03:06 全部=false")
	r.quiet["b"] = false
	r.run(20 * time.Second)
	r.want("领头的那台先回来，还是同一起", "b:a 从03:02 全部=false | c:c 从03:06 全部=false")

	all := newSilenceRig(t, "a", "b", "c", "laptop?")
	all.quiet = map[string]bool{"a": true, "b": true, "c": true}
	all.run(6 * time.Minute)
	all.want("平时会关机的那台还在，不影响说全部", "a:a,b,c 从03:01 全部=true")
}

// 平时会关机的只记下来，不算一起
func TestSilence_SometimesOff(t *testing.T) {
	r := newSilenceRig(t, "a", "laptop?")
	r.quiet = map[string]bool{"a": true, "laptop": true}
	r.run(6 * time.Minute)
	r.want("只说 a", "a:a 从03:01 全部=false")
	if list, _ := r.s.Silences(t.Context(), r.ids["laptop"], 9); len(list) != 1 {
		t.Errorf("平时会关机的也要记下来：%+v", list)
	}
	if _, err := r.s.SetSometimesOff(t.Context(), r.ids["a"], true); err != nil {
		t.Fatal(err)
	}
	r.want("标上之后不再说")
}

// Station 不来取、主控停着的那一段不算：重新接得上之后再给满 5 分钟
func TestSilence_OurOwnGapsDoNotCount(t *testing.T) {
	r := newSilenceRig(t, "a", "b")
	r.away = true
	r.run(time.Hour)
	r.want("Station 一小时没来取")
	r.away, r.quiet = false, map[string]bool{"a": true}
	r.run(SilentAfter - 20*time.Second)
	r.want("刚接上")
	r.run(40 * time.Second)
	r.want("接上 5 分钟了，a 还没有", "a:a 从04:01 全部=false")

	r = newSilenceRig(t, "a", "b")
	r.now = r.now.Add(3 * time.Hour) // 主控停了三小时，起来之后 a 一直没有声音
	r.restart()
	r.quiet["a"] = true
	r.run(SilentAfter - 20*time.Second)
	r.want("主控刚起来")
}

// 拿掉的机器不再说它；领头的拿掉了，剩下的照说
func TestSilence_Removed(t *testing.T) {
	r := newSilenceRig(t, "a", "b", "c")
	r.quiet = map[string]bool{"a": true, "b": true}
	r.run(6 * time.Minute)
	if _, err := r.s.Revoke(t.Context(), r.ids["a"]); err != nil {
		t.Fatal(err)
	}
	delete(r.ids, "a")
	r.want("领头的拿掉了", "b:b 从03:01 全部=false")
}

// noStore 什么都写得进去的库
type noStore struct{ database.MachineRepository }

func (noStore) NoteSeen(context.Context, string, time.Time) error             { return nil }
func (noStore) BeginSilence(context.Context, string, string, time.Time) error { return nil }

// 定时的那一个循环真的在看
func TestStart_JudgesAndSaves(t *testing.T) {
	repo := openMachineRepo(t)
	s := newService(t, repo)
	m, _ := mustAdd(t, s, "c1", "a")
	synctest.Test(t, func(t *testing.T) {
		s.intake.relay = newRelay(time.Now)
		s.registry.repo = noStore{}
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		station(ctx, s, "c1", func(agentproto.MachineBatch) string { return "" })
		s.registry.seen(m.ID)
		s.Start()
		time.Sleep(SilentAfter + time.Minute)
		synctest.Wait()
		if got := s.Episodes(); len(got) != 1 {
			t.Errorf("没有看出来：%+v", got)
		}
		s.Stop()
	})
}

// 没有声音的那一段记成机器关着，判脚本时不算；吊销之后不留
func TestOffSpans(t *testing.T) {
	r := newSilenceRig(t, "a", "b")
	if off, _ := r.s.OffSpans(t.Context(), r.ids["a"]); len(off) != 0 {
		t.Fatalf("还没有停过：%+v", off)
	}
	stopped := r.now
	r.quiet["a"] = true
	r.run(20 * time.Minute)
	if off, _ := r.s.OffSpans(t.Context(), r.ids["a"]); len(off) != 0 {
		t.Errorf("还没有回来，不知道到什么时候：%+v", off)
	}
	r.quiet["a"] = false
	r.run(time.Minute)
	off, _ := r.s.OffSpans(t.Context(), r.ids["a"])
	if len(off) != 1 || off[0].From.Sub(stopped).Abs() > time.Minute || off[0].To.Sub(stopped.Add(20*time.Minute)).Abs() > time.Minute {
		t.Errorf("停了 20 分钟：%+v，从 %s 起", off, stopped)
	}
	if off, _ := r.s.OffSpans(t.Context(), r.ids["b"]); len(off) != 0 {
		t.Errorf("另一台没有停过：%+v", off)
	}
}

// 快照里的脚本记到登记着的那一台头上；没登记的、别的集群的不记；吊销之后不留
func TestEnrichSnapshot_Scripts(t *testing.T) {
	r := newSilenceRig(t, "a", "b")
	script := func(host string) machine.Script {
		return machine.Script{Machine: host, Kind: machine.ScriptCron, Name: "backup", User: "root", At: r.now, Runs: []machine.ScriptRun{{Start: r.now, Result: machine.RunOK}}}
	}
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{MachineScripts: []machine.Script{script("a"), script("stranger")}}}
	r.s.EnrichSnapshot("c2", snap)
	count := func(name string) int {
		return len(r.s.Scripts(t.Context(), Machine{ID: r.ids[name]}))
	}
	if count("a") != 0 {
		t.Error("别的集群送来的记到了它头上")
	}
	r.s.EnrichSnapshot("c1", snap)
	if count("a") != 1 || count("b") != 0 {
		t.Errorf("a 有 %d 个，b 有 %d 个", count("a"), count("b"))
	}
	if _, err := r.s.Revoke(t.Context(), r.ids["a"]); err != nil {
		t.Fatal(err)
	}
	if count("a") != 0 {
		t.Error("吊销之后还留着")
	}
}
