package onecause

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

var broke = time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)

// workload 一起工作负载没就绪的；编号就是名字
func workload(name string, late time.Duration) Incident {
	return Incident{ID: name, Subject: "shop/deployment/" + name, Object: "shop/deployment/" + name, StartedAt: broke.Add(late)}
}

func entry(name string, late time.Duration) Incident {
	return Incident{ID: "entry-" + name, Subject: "shop/ingress/" + name, Object: "shop/deployment/" + name, StartedAt: broke.Add(late), Unreachable: true, Host: name + ".example.com"}
}

func with(inc Incident, change func(*Incident)) Incident {
	change(&inc)
	return inc
}

func byDB(inc Incident, name string) Incident {
	inc.Blamed = "database|" + name
	return inc
}

func in(trouble aiops.Trouble, inc Incident) Incident {
	inc.Trouble = trouble
	return inc
}

// under 挂在 root 下面
func under(root string, inc Incident) Incident {
	inc.Root = root
	return inc
}

func down(inc Incident) Incident {
	inc.Down = true
	return inc
}

// released 名字以 released- 开头的一分钟前自己发布过
func released(inc Incident) time.Time {
	if strings.HasPrefix(inc.ID, "released-") {
		return inc.StartedAt.Add(-time.Minute)
	}
	return time.Time{}
}

func inGroup(inc Incident, id, kind string) Incident {
	inc.Group, inc.Kind = id, kind
	return inc
}

func TestDecide(t *testing.T) {
	const s, m = time.Second, time.Minute
	tunnel := workload("tunnel", 0)
	logs := Incident{ID: "logs", Subject: "_cluster/logs/global", Object: "_cluster/logs/global", StartedAt: broke.Add(4 * m), Logs: true}
	node := Incident{ID: "node", Subject: "_cluster/node/node-1", Object: "_cluster/node/node-1", StartedAt: broke.Add(-2 * m), Node: true}
	together, byEntry := model.CoGroupKindTogether, model.CoGroupKindEntry
	for _, c := range []struct {
		name  string
		open  []Incident
		want  string        // 「种类 代表：里面的几起」；几件用；隔开，没有为空
		moved time.Duration // 有节点在这时候不就绪、被封锁；0 = 没有
	}{
		{"一处坏", []Incident{workload("a", 0)}, "", 0},
		{"两处同时坏：太常见，不合", []Incident{workload("a", 0), workload("b", 10*s)}, "", 0},
		{"三处两分钟里一起坏", []Incident{workload("a", 0), workload("b", 60*s), workload("c", 120*s)}, "together a：a b c", 0},
		{"第三处晚了三分钟", []Incident{workload("a", 0), workload("b", 60*s), workload("c", 180*s)}, "", 0},
		{"三个入口一起打不开只算一处", []Incident{entry("a", 0), entry("b", 0), workload("c", 20*s)}, "", 0},
		{"入口、两个工作负载：由工作负载代表", []Incident{entry("a", 0), entry("b", 0), workload("c", 20*s), workload("d", 30*s)}, "together c：entry-a entry-b c d", 0},
		{"同一个工作负载与它的服务只算一处", []Incident{workload("a", 0), with(workload("a", 0), func(i *Incident) { i.ID, i.Subject = "svc", "shop/service/a" }), workload("b", 0)}, "", 0},
		{"挂在同一个源头下面的只算一处", []Incident{workload("a", 0), with(workload("b", 0), func(i *Incident) { i.Root = "a" }), workload("c", 0)}, "", 0},
		{"挂在下面的不另记进去", []Incident{workload("a", 0), with(workload("b", 0), func(i *Incident) { i.Root = "a" }), workload("c", 0), workload("d", 0)}, "together a：a c d", 0},
		{"轻的不凑数", []Incident{workload("a", 0), workload("b", 0), with(workload("c", 0), func(i *Incident) { i.Slight = true })}, "", 0},
		{"凑够了轻的跟着进来，错误日志晚几分钟也跟着进来", []Incident{workload("a", 0), workload("b", 0), workload("c", 0), with(workload("d", 10*s), func(i *Incident) { i.Slight = true }), logs}, "together a：a b c d logs", 0},
		{"刚发布过的不算", []Incident{workload("a", 0), workload("b", 0), workload("released-c", 0)}, "", 0},
		{"刚发布过的不合进来", []Incident{workload("a", 0), workload("b", 0), workload("c", 0), workload("released-d", 0)}, "together a：a b c", 0},
		{"三个各自发布的，发布相隔一分多钟", []Incident{workload("released-a", 0), workload("released-b", 40*s), workload("released-c", 80*s)}, "", 0},
		{"同一个命名空间里一起发布的几个：是同一次操作", []Incident{workload("released-a", 0), workload("released-b", 5*s), workload("released-c", 10*s)}, "together released-a：released-a released-b released-c", 0},
		{"平时就常常坏的不算", []Incident{workload("often-a", 0), workload("b", 0), workload("c", 0)}, "", 0},
		{"计划内的不算", []Incident{workload("a", 0), workload("b", 0), with(workload("c", 0), func(i *Incident) { i.Planned = true })}, "", 0},
		{"坏起的时刻说不准的不算", []Incident{workload("a", 0), workload("b", 0), with(workload("c", 0), func(i *Incident) { i.Vague = true })}, "", 0},
		{"节点刚出过事：照节点那一种归", []Incident{node, workload("a", 0), workload("b", 0), workload("c", 0)}, "", 0},
		{"节点刚被封锁、在腾空", []Incident{workload("a", 0), workload("b", 0), workload("c", 0)}, "", -4 * m},
		{"节点半小时前就封锁着", []Incident{workload("a", 0), workload("b", 0), workload("c", 0)}, "together a：a b c", -30 * m},
		{"同一个对象后来又出的事不算进来", []Incident{inGroup(workload("a", 0), "a", together), inGroup(workload("b", 0), "a", together), inGroup(workload("c", 0), "a", together), with(entry("a", 5*time.Hour), func(i *Incident) { i.ID = "later" })}, "together a：a b c", 0},
		{"同一次发布带的已经知道原因", []Incident{inGroup(workload("a", 0), "a", model.CoGroupKindRelease), inGroup(workload("b", 0), "a", model.CoGroupKindRelease), workload("c", 0), workload("d", 0)}, "", 0},
		{"合过之后又来一处", []Incident{inGroup(workload("b", 60*s), "b", together), inGroup(workload("a", 0), "b", together), inGroup(workload("c", 0), "b", together), workload("e", 100*s)}, "together b：a c b e", 0},
		{"第三处先由入口合进来，它自己的工作负载后来才开、入口改归到它下面：工作负载也进来", []Incident{inGroup(workload("a", 0), "a", together), inGroup(workload("b", 0), "a", together),
			with(inGroup(entry("c", 40*s), "a", together), func(i *Incident) { i.Root = "c" }), workload("c", 60*s)}, "together a：a b c", 0},
		{"第三处的入口已经好了、只剩两处：不再往里收", []Incident{inGroup(workload("a", 0), "a", together), inGroup(workload("b", 0), "a", together), workload("c", 90*s)}, "", 0},
		{"合过之后很久才坏的不进来", []Incident{inGroup(workload("a", 0), "a", together), inGroup(workload("b", 0), "a", together), inGroup(workload("c", 0), "a", together), workload("e", 10*m)}, "together a：a b c", 0},
		{"合过的一件只剩一个又坏了，旁边正好坏了别的：不拉进去", []Incident{inGroup(workload("b", 0), "a", together), workload("e", 30*s)}, "", 0},
		{"合过的一件代表已经好了，又有三处一起坏：另立代表", []Incident{inGroup(workload("b", 0), "a", together), workload("e", 30*s), workload("f", 40*s)}, "together b：b e f", 0},

		{"组件断了、几个入口打不开", []Incident{entry("a", 0), entry("b", 20*s), tunnel}, "entry tunnel：tunnel entry-a entry-b", 0},
		{"入口原来自成一组", []Incident{inGroup(entry("a", 0), "entry-a", model.CoGroupKindSimultaneous), inGroup(entry("b", 0), "entry-a", model.CoGroupKindSimultaneous), workload("tunnel", 90*s)}, "entry tunnel：entry-a entry-b tunnel", 0},
		{"组件断了，只有一个入口打不开", []Incident{entry("a", 0), tunnel}, "", 0},
		{"两个入口不经过这个组件", []Incident{entry("elsewhere-a", 0), entry("elsewhere-b", 0), tunnel}, "", 0},
		{"入口十分钟之后才打不开", []Incident{entry("a", 10*m), entry("b", 10*m), tunnel}, "", 0},
		{"入口背后自己坏着的不算组件带的", []Incident{workload("a", 0), with(entry("a", 0), func(i *Incident) { i.Root = "a" }), workload("b", 0), with(entry("b", 0), func(i *Incident) { i.Root = "b" }), with(tunnel, func(i *Incident) { i.StartedAt = broke.Add(-150 * s) })}, "", 0},
		{"组件、入口之外还有两处：合成一件，组件代表", []Incident{entry("a", 0), entry("b", 20*s), tunnel, workload("c", 30*s), workload("d", 30*s)}, "together tunnel：tunnel entry-a entry-b c d", 0},
		{"两个被同一个数据库拖坏", []Incident{byDB(workload("a", 0), "db1"), byDB(workload("b", 4*m), "db1"), workload("c", 0)}, "dependency a：a b", 0},
		{"被两个不同的数据库拖坏", []Incident{byDB(workload("a", 0), "db1"), byDB(workload("b", 0), "db2")}, "", 0},
		{"只有一个被数据库拖坏", []Incident{byDB(workload("a", 0), "db1"), workload("b", 0)}, "", 0},
		{"同一个数据库，隔了二十分钟", []Incident{byDB(workload("a", 0), "db1"), byDB(workload("b", 20*m), "db1")}, "", 0},
		{"被同一个数据库拖坏的三个，只算一处：旁边一个不相干的不合进来", []Incident{byDB(workload("a", 0), "db1"), byDB(workload("b", 0), "db1"), byDB(workload("c", 0), "db1"), workload("d", 30*s)}, "dependency a：a b c", 0},
		{"组件与入口只算一处：旁边一个不相干的不合进来", []Incident{entry("a", 0), entry("b", 0), tunnel, workload("d", 30*s)}, "entry tunnel：tunnel entry-a entry-b", 0},
		{"一片入口与一片被同一处拖坏的，同一刻：是一件", []Incident{entry("a", 0), entry("b", 0), entry("e", 0), byDB(workload("c", 20*s), "db1"), byDB(workload("d", 30*s), "db1")}, "together c：entry-a entry-b entry-e c d", 0},
		{"先看出组件与入口，再看出别处", []Incident{inGroup(entry("a", 0), "tunnel", byEntry), inGroup(entry("b", 0), "tunnel", byEntry), inGroup(tunnel, "tunnel", byEntry), workload("c", 30*s), workload("d", 30*s)}, "together tunnel：tunnel entry-a entry-b c d", 0},

		{"自己说得清为什么坏的不凑数", []Incident{workload("a", 0), workload("b", 0), in(aiops.TroubleMemoryKilled, workload("c", 0))}, "", 0},
		{"凑够了也不把它合进来，不管先坏后坏", []Incident{in(aiops.TroubleImage, workload("a", 0)), workload("b", 10*s), workload("c", 20*s), workload("d", 30*s), in(aiops.TroubleMemoryKilled, workload("e", 40*s))}, "together b：b c d", 0},
		{"各有各说得清的原因", []Incident{in(aiops.TroubleImage, workload("a", 0)), in(aiops.TroubleMemoryKilled, workload("b", 0)), in(aiops.TroubleCannotStart, workload("c", 0)), workload("d", 0), workload("e", 0)}, "", 0},
		{"三处一起拉不到镜像：是同一件事", []Incident{in(aiops.TroubleImage, workload("a", 0)), in(aiops.TroubleImage, workload("b", 0)), in(aiops.TroubleImage, workload("c", 0))}, "together a：a b c", 0},
		{"都拉不到镜像的一件，后来的同一样照收", []Incident{inGroup(in(aiops.TroubleImage, workload("a", 0)), "a", together), inGroup(in(aiops.TroubleImage, workload("b", 0)), "a", together), inGroup(in(aiops.TroubleImage, workload("c", 0)), "a", together), in(aiops.TroubleImage, workload("d", 60*s))}, "together a：a b c d", 0},
		{"合成了的一件，后来的一处另有原因：不收", []Incident{inGroup(workload("a", 0), "a", together), inGroup(workload("b", 0), "a", together), inGroup(workload("c", 0), "a", together), in(aiops.TroubleMemoryKilled, workload("d", 60*s))}, "together a：a b c", 0},
		{"合在里面的一处后来自己内存超限：还在里面", []Incident{inGroup(workload("a", 0), "a", together), inGroup(in(aiops.TroubleMemoryKilled, workload("b", 0)), "a", together), inGroup(workload("c", 0), "a", together)}, "together a：a b c", 0},
		{"被同一个数据库拖坏的两个，旁边一个内存超限、一个没就绪", []Incident{byDB(workload("a", 0), "db1"), byDB(workload("b", 0), "db1"), in(aiops.TroubleMemoryKilled, workload("c", 0)), workload("d", 0)}, "dependency a：a b", 0},

		{"挂在别人下面、自己也断着的写进来，只是跟着慢的不写", []Incident{workload("a", 0), under("a", down(workload("b", 10*s))), under("a", workload("x", 10*s)), workload("c", 0), workload("d", 0)}, "together a：a c d b", 0},
		{"挂在用同一个数据库的别人下面、自己也在调它的写进来", []Incident{byDB(workload("a", 0), "db1"), byDB(workload("b", 0), "db1"), under("a", byDB(workload("c", 30*s), "db1")), under("a", workload("x", 30*s))}, "dependency a：a b c", 0},
		{"几个网址一起打不开自成一组，背后坏了四处、两两互相调用", []Incident{
			under("a", inGroup(entry("b", 0), "entry-b", model.CoGroupKindSimultaneous)), under("c", inGroup(entry("d", 0), "entry-b", model.CoGroupKindSimultaneous)), under("c", inGroup(entry("c", 0), "entry-b", model.CoGroupKindSimultaneous)),
			workload("a", 0), workload("b", 40*s), workload("c", 20*s), workload("d", 60*s)}, "together a：a c b d", 0},
		{"挂在别处下面的服务不把它自己的工作负载带过去算一处", []Incident{workload("a", 0), under("a", with(workload("b", 0), func(i *Incident) { i.ID, i.Subject = "svc-b", "shop/service/b" })), workload("b", 0), workload("c", 0)}, "together a：a b c", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			asked := Around{
				Through: func(object, host string) bool {
					return object == "shop/deployment/tunnel" && !strings.HasPrefix(host, "elsewhere")
				},
				ReleasedAt: released,
				Often:      func(inc Incident) bool { return strings.HasPrefix(inc.ID, "often-") },
				NodeMoved: func(from, to time.Time) bool {
					return c.moved != 0 && !broke.Add(c.moved).Before(from) && !broke.Add(c.moved).After(to)
				},
			}
			var got []string
			for _, g := range Decide(c.open, asked, broke.Add(5*m)) {
				got = append(got, fmt.Sprintf("%s %s：%s", g.Kind, g.ID, strings.Join(g.Members, " ")))
			}
			if s := strings.Join(got, "；"); s != c.want {
				t.Errorf("得 %q，该 %q", s, c.want)
			}
		})
	}
}

// 凑不够数时不去查库
func TestDecide_AsksOnlyWhenEnough(t *testing.T) {
	asked := 0
	around := Around{Through: func(string, string) bool { return false }, ReleasedAt: func(Incident) time.Time { asked++; return time.Time{} }, Often: func(Incident) bool { asked++; return false }, NodeMoved: func(time.Time, time.Time) bool { return false }}
	two := []Incident{workload("a", 0), workload("b", 0)}
	if Decide(two, around, broke.Add(time.Minute)); asked != 0 {
		t.Errorf("两处就问了 %d 次", asked)
	}
	if Decide(append(slices.Clone(two), workload("c", 0)), around, broke.Add(time.Minute)); asked == 0 {
		t.Error("三处却没问")
	}
}

// 坏了半小时还没合过的，不再合
func TestDecide_TooLate(t *testing.T) {
	around := Around{Through: func(string, string) bool { return false }, ReleasedAt: released, Often: func(Incident) bool { return false }, NodeMoved: func(time.Time, time.Time) bool { return false }}
	open := []Incident{workload("a", 0), workload("b", 0), workload("c", 0)}
	if got := Decide(open, around, broke.Add(31*time.Minute)); len(got) != 0 {
		t.Errorf("得 %+v", got)
	}
}

// 有别处也是这时候坏的，自动调查先等到坏起之后五分钟；只有一处、或已经合成了的不等
func TestCompany(t *testing.T) {
	a, b := workload("a", 0), workload("b", 30*time.Second)
	if got := Company([]Incident{a}, broke.Add(2*time.Minute)); len(got) != 0 {
		t.Errorf("只有一处也等：%v", got)
	}
	got := Company([]Incident{a, b}, broke.Add(2*time.Minute))
	if !got["a"].Equal(broke.Add(5*time.Minute)) || !got["b"].Equal(broke.Add(5*time.Minute+30*time.Second)) {
		t.Errorf("得 %v", got)
	}
	if got := Company([]Incident{a, b}, broke.Add(6*time.Minute)); len(got) != 0 {
		t.Errorf("过了五分钟还等：%v", got)
	}
	a, b = inGroup(a, "a", model.CoGroupKindTogether), inGroup(b, "a", model.CoGroupKindTogether)
	if got := Company([]Incident{a, b}, broke.Add(2*time.Minute)); len(got) != 0 {
		t.Errorf("合成了还等：%v", got)
	}
}
