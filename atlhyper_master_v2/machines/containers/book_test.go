package containers

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master_v2/machines/items"
	"AtlHyper/atlhyper_master_v2/machines/items/itemstest"
	"AtlHyper/model_v3/machine"
)

const host = "m1"

var t0 = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

// docker 假的一台机器：容器起、停、删，一分钟看一次
type docker struct {
	t      *testing.T
	book   *Book
	now    time.Time
	booted time.Time
	ids    int
	up     map[string]*running
	halted map[string]time.Time // 编号 → 目录最近一次变过
	hung   bool                 // Docker 答不上来：在跑的一个都看不到，目录照样在
	most   int                  // 最多列几个停着的，0 = 不限
}

type running struct {
	machine.Container
	since time.Time
}

func newDocker(t *testing.T) *docker {
	d := &docker{t: t, now: t0, up: map[string]*running{}, halted: map[string]time.Time{}}
	d.book = NewBook(&itemstest.Memory{}, d, func() time.Time { return d.now })
	return d
}

func (d *docker) BootedAt(string) time.Time { return d.booted }

// run 起一个，已经开了 before 这么久；project 为空 = 不是 compose 起的
func (d *docker) run(name, project string, before time.Duration) {
	d.ids++
	d.up[name] = &running{Container: machine.Container{ID: fmt.Sprintf("%064x", d.ids), Name: name, Image: "shop/web:1", Project: project}, since: d.now.Add(-before)}
}

func (d *docker) stop(names ...string) {
	for _, name := range names {
		d.halted[d.up[name].ID] = d.now
		delete(d.up, name)
	}
}

func (d *docker) remove(names ...string) {
	for _, name := range names {
		id := d.book.store.Of(host)[slices.IndexFunc(d.book.store.Of(host), func(e items.Entry[Record]) bool { return e.Name == name })].State.Last.ID
		delete(d.halted, id)
		delete(d.up, name)
	}
}

// pass 过这么久，一分钟看一次
func (d *docker) pass(long time.Duration) {
	for end := d.now.Add(long); d.now.Before(end); {
		d.now = d.now.Add(time.Minute)
		d.look()
	}
}

func (d *docker) look() {
	seen := &machine.Containers{Machine: "backup-01", At: d.now, List: []machine.Container{}}
	for _, one := range d.up {
		c := one.Container
		c.UptimeSeconds = int64(d.now.Sub(one.since).Seconds())
		if !d.hung {
			seen.List, seen.SeenAt = append(seen.List, c), d.now
		}
	}
	for id, at := range d.halted {
		seen.Stopped = append(seen.Stopped, machine.StoppedContainer{ID: id, ChangedAt: at})
	}
	for _, one := range d.up {
		if d.hung {
			seen.Stopped = append(seen.Stopped, machine.StoppedContainer{ID: one.ID, ChangedAt: one.since})
		}
	}
	if d.most > 0 && len(seen.Stopped) > d.most {
		seen.Stopped, seen.Partial = seen.Stopped[:d.most], true
	}
	d.book.Note(host, seen)
}

// reported 现在说停了的那几个
func (d *docker) reported() string {
	var out []string
	for _, one := range d.book.Now(host, t0.Add(-time.Hour)).Stopped {
		out = append(out, one.Container)
	}
	return strings.Join(out, " ")
}

func (d *docker) why(name string) Why {
	list, _, _ := d.book.Of(host)
	for _, c := range list {
		if c.Name == name && c.State.Stopped != nil {
			return c.State.Stopped.Why
		}
	}
	return "没有停着的 " + Why(name)
}

// 开着的服务停了：5 分钟没有起来就说，说得出什么时候停的、开了多久；又起来了就好了
func TestStopped_Service(t *testing.T) {
	for name, project := range map[string]string{"shop-web-1": "shop", "redis": ""} {
		d := newDocker(t)
		d.run(name, project, 9*24*time.Hour)
		d.run("other", "", 9*24*time.Hour)
		d.pass(10 * time.Minute)
		if list, _, _ := d.book.Of(host); len(list) != 2 || list[0].Now != Running || list[1].Now != Running {
			t.Fatalf("在跑的：%+v", list)
		}
		stoppedAt := d.now
		d.stop(name)
		if d.pass(4 * time.Minute); d.reported() != "" {
			t.Errorf("%s 才停 4 分钟就说了", name)
		}
		if d.pass(time.Minute); d.reported() != name {
			t.Fatalf("%s 停了 5 分钟还没有说，不说的原因 %q", name, d.why(name))
		}
		now := d.book.Now(host, t0)
		if one := now.Stopped[0]; !one.Since.Equal(stoppedAt) || one.RanFor != int64((9*24*time.Hour+10*time.Minute).Seconds()) || one.Image != "shop/web:1" {
			t.Errorf("%+v", one)
		}
		d.run(name, project, 0)
		if d.pass(time.Minute); d.reported() != "" {
			t.Error("又起来了还在说")
		}
		if over, known := d.book.Now(host, t0).Over(name); over != "" || !known {
			t.Errorf("又起来了：%q %v", over, known)
		}
	}
}

// 不该说的
func TestStopped_NotReported(t *testing.T) {
	const days = 9 * 24 * time.Hour
	for name, tc := range map[string]struct {
		do   func(d *docker)
		of   string
		want Why
	}{
		"docker run --rm：停下来就删掉了": {func(d *docker) {
			d.run("job", "", days)
			d.pass(5 * time.Minute)
			d.stop("job")
			d.remove("job")
		}, "job", "没有停着的 job"},
		"停下来之后有人删掉了": {func(d *docker) {
			d.run("web", "", days)
			d.pass(5 * time.Minute)
			d.stop("web")
			d.pass(3 * time.Minute)
			d.remove("web")
		}, "web", "没有停着的 web"},
		"换了版本重建，编号变了": {func(d *docker) {
			d.run("shop-web-1", "shop", days)
			d.pass(5 * time.Minute)
			d.stop("shop-web-1")
			d.pass(2 * time.Minute)
			d.remove("shop-web-1")
			d.run("shop-web-1", "shop", 0)
		}, "shop-web-1", "没有停着的 shop-web-1"},
		"compose run 起的一次性的": {func(d *docker) {
			d.run("shop-task-run-1", "shop", days)
			d.up["shop-task-run-1"].OneOff = true
			d.pass(5 * time.Minute)
			d.stop("shop-task-run-1")
		}, "shop-task-run-1", WhyOneOff},
		"没有起名字的": {func(d *docker) {
			d.run("happy_turing3", "", days)
			d.pass(5 * time.Minute)
			d.stop("happy_turing3")
		}, "happy_turing3", WhyUnnamed},
		"compose 里跑几十秒就结束的（建表那一类）": {func(d *docker) {
			d.run("shop-migrate-1", "shop", 0)
			d.pass(3 * time.Minute)
			d.stop("shop-migrate-1")
		}, "shop-migrate-1", WhyShort},
		"单独起的，跑了几个小时就结束的": {func(d *docker) {
			d.run("train", "", 5*time.Hour)
			d.pass(5 * time.Minute)
			d.stop("train")
		}, "train", WhyShort},
		"compose down、compose stop：一组的一起停": {func(d *docker) {
			d.run("shop-web-1", "shop", days)
			d.run("shop-db-1", "shop", days)
			d.run("redis", "", days)
			d.pass(5 * time.Minute)
			d.stop("shop-web-1")
			d.pass(time.Minute)
			d.stop("shop-db-1")
		}, "shop-web-1", WhyTogether},
		"整台机器上的一起停": {func(d *docker) {
			d.run("web", "", days)
			d.run("redis", "", days)
			d.pass(5 * time.Minute)
			d.stop("web", "redis")
		}, "web", WhyTogether},
		"机器重启之后没有起来": {func(d *docker) {
			d.run("web", "", days)
			d.run("redis", "", days)
			d.pass(5 * time.Minute)
			d.stop("web")
			d.now = d.now.Add(2 * time.Minute)
			d.booted = d.now
		}, "web", WhyReboot},
		"没有删，几分钟里又起来了": {func(d *docker) {
			d.run("web", "", days)
			d.pass(5 * time.Minute)
			d.stop("web")
			d.pass(4 * time.Minute)
			d.run("web", "", 0)
		}, "web", "没有停着的 web"},
		"Docker 答不上来：在跑的一个都看不到，目录没有变过": {func(d *docker) {
			d.run("web", "", days)
			d.pass(5 * time.Minute)
			d.hung = true
		}, "web", "没有停着的 web"},
		"停着的太多，说不出它还在不在": {func(d *docker) {
			d.run("other", "", days)
			d.run("web", "", days)
			d.pass(5 * time.Minute)
			d.most = 1
			d.halted["a"], d.halted["b"] = d.now, d.now
			delete(d.up, "web")
		}, "web", "没有停着的 web"},
	} {
		d := newDocker(t)
		tc.do(d)
		d.pass(3 * time.Hour)
		if got := d.reported(); got != "" {
			t.Errorf("%s：说了 %s", name, got)
		}
		if got := d.why(tc.of); got != tc.want {
			t.Errorf("%s：原因是 %q，要 %q", name, got, tc.want)
		}
	}
}

// 看不出它怎样的说不知道，不说停了，也不当成删掉了：Docker 答不上来、停着的太多没有列全、机器没有数据了
func TestOf_Unknown(t *testing.T) {
	for name, do := range map[string]func(d *docker){
		"Docker 答不上来": func(d *docker) { d.hung = true; d.pass(10 * time.Minute) },
		"没有列全": func(d *docker) {
			d.most, d.halted["a"], d.halted["b"] = 1, d.now, d.now
			delete(d.up, "web")
			d.pass(10 * time.Minute)
		},
		"没有数据了": func(d *docker) { d.now = d.now.Add(10 * time.Minute) },
	} {
		d := newDocker(t)
		d.run("web", "", 9*24*time.Hour)
		d.pass(5 * time.Minute)
		do(d)
		if list, _, _ := d.book.Of(host); len(list) != 1 || list[0].Now != Unknown {
			t.Errorf("%s：%+v", name, list)
		}
	}
}

// 每晚起来跑一阵的：头两回说得错，之后就知道它平时来来去去；开满一天的服务不算
func TestStopped_ComesAndGoes(t *testing.T) {
	nights := func(long time.Duration) (said int) {
		d := newDocker(t)
		d.run("other", "", 9*24*time.Hour)
		for range 6 {
			d.run("shop-backup-1", "shop", 0)
			d.pass(long)
			d.stop("shop-backup-1")
			if d.pass(10 * time.Minute); d.reported() != "" {
				said++
			}
			d.pass(4 * time.Hour)
		}
		return said
	}
	if got := nights(30 * time.Minute); got != shortStays {
		t.Errorf("每晚跑半小时的说了 %d 回", got)
	}
	if got := nights(25 * time.Hour); got != 6 {
		t.Errorf("每回都开满一天的服务只说了 %d 回", got)
	}
}

// 停了算不算出了事只在满 5 分钟时定一次：同一组的后来又起来了几个，不翻回来说
func TestStopped_DecidedOnce(t *testing.T) {
	d := newDocker(t)
	d.run("shop-web-1", "shop", 9*24*time.Hour)
	d.run("shop-db-1", "shop", 9*24*time.Hour)
	d.pass(5 * time.Minute)
	d.stop("shop-web-1", "shop-db-1")
	d.pass(time.Hour)
	d.run("shop-db-1", "shop", 0)
	if d.pass(time.Hour); d.reported() != "" || d.why("shop-web-1") != WhyTogether {
		t.Errorf("说了 %q，原因 %q", d.reported(), d.why("shop-web-1"))
	}
}

// 为什么不说了：有人让它不提醒、删掉了、一阵子没看到 Docker 了
func TestNow_Over(t *testing.T) {
	stopped := func() *docker {
		d := newDocker(t)
		d.run("web", "", 9*24*time.Hour)
		d.run("redis", "", 9*24*time.Hour)
		d.pass(5 * time.Minute)
		d.stop("web")
		if d.pass(6 * time.Minute); d.reported() != "web" {
			t.Fatalf("没有说停了：%q", d.why("web"))
		}
		return d
	}
	for name, tc := range map[string]struct {
		do    func(d *docker)
		over  string
		known bool
	}{
		"有人让它不提醒": {func(d *docker) {
			if err := d.book.SetQuiet(t.Context(), items.Ref{MachineID: host, Kind: Kind, Name: "web"}, true); err != nil {
				t.Fatal(err)
			}
		}, aiops.ItemOverQuiet, true},
		"删掉了":           {func(d *docker) { d.remove("web"); d.pass(time.Minute) }, aiops.ItemOverGone, true},
		"又起来了":          {func(d *docker) { d.run("web", "", 0); d.pass(time.Minute) }, "", true},
		"一阵子没看到 Docker": {func(d *docker) { d.now = d.now.Add(time.Hour) }, "", false},
	} {
		d := stopped()
		tc.do(d)
		if d.reported() != "" {
			t.Errorf("%s：还在说", name)
		}
		if over, known := d.book.Now(host, t0).Over("web"); over != tc.over || known != tc.known {
			t.Errorf("%s：%q %v", name, over, known)
		}
	}
	d := stopped()
	if over, known := d.book.Now(host, t0).Over("never-seen"); over != aiops.ItemOverGone || !known {
		t.Errorf("没有这一个：%q %v", over, known)
	}
	if got := d.book.Now(host, d.now).Stopped; len(got) != 0 {
		t.Errorf("登记之前就停了的也说了：%+v", got)
	}
}

// 重启主控：平时怎样、停没停、有没有人让它不提醒都接着；主控不在时停了的，按目录变过的时刻说
func TestLoad_Continues(t *testing.T) {
	repo := &itemstest.Memory{}
	d := newDocker(t)
	d.book = NewBook(repo, d, func() time.Time { return d.now })
	d.run("web", "", 9*24*time.Hour)
	d.run("redis", "", 9*24*time.Hour)
	d.pass(30 * time.Minute)
	d.book.Save(t.Context())
	stoppedAt := d.now.Add(10 * time.Minute)
	d.now = stoppedAt
	d.stop("web")
	d.now = d.now.Add(2 * time.Minute)
	d.book = NewBook(repo, d, func() time.Time { return d.now })
	if err := d.book.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if d.look(); d.reported() != "" {
		t.Error("停了才 2 分钟就说了")
	}
	d.pass(4 * time.Minute)
	if now := d.book.Now(host, t0); len(now.Stopped) != 1 || !now.Stopped[0].Since.Equal(stoppedAt) {
		t.Errorf("%+v", now.Stopped)
	}
}

// 随手起、马上删掉的不留着；一直停在那里的不会过一阵就当成没有了
func TestSave_Sweeps(t *testing.T) {
	d := newDocker(t)
	d.run("web", "", 9*24*time.Hour)
	d.run("redis", "", 9*24*time.Hour)
	for i := range 30 {
		name := fmt.Sprintf("eager_curie%d", i)
		d.run(name, "", 0)
		d.pass(2 * time.Minute)
		d.stop(name)
		d.remove(name)
	}
	d.stop("web")
	d.pass(10 * time.Minute)
	d.book.Save(t.Context())
	if left := d.book.store.Of(host); len(left) != 2 {
		t.Errorf("留着 %d 个", len(left))
	}
	for range 20 * 24 { // 二十天
		d.now = d.now.Add(time.Hour)
		d.look()
		d.book.Save(t.Context())
	}
	if d.reported() != "web" {
		t.Errorf("停了二十天，现在说的是 %q", d.reported())
	}
}
