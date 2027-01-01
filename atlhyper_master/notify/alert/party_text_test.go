package alert

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

func party(subject string, trouble aiops.Trouble) GroupParty {
	return GroupParty{Subject: subject, Trouble: trouble}
}

func added(p GroupParty) GroupParty { p.Added = true; return p }
func good(p GroupParty) GroupParty  { p.Good = true; return p }

// 合成的那一条逐个写出名字与毛病：先写哪几个怎么了，再写是不是同一个原因；名字写不下的写一共几个
func TestOneCauseText(t *testing.T) {
	const down, killed, slow = aiops.TroubleDown, aiops.TroubleMemoryKilled, aiops.TroubleSlow
	at := time.Date(2000, 1, 3, 10, 22, 0, 0, time.UTC)
	db := &aiops.SharedObject{Kind: aiops.SharedDatabase, Name: "mysql:orders", Source: true}
	many := []GroupParty{party("a/deployment/a1", down), party("a/deployment/a2", down), party("a/deployment/a3", down), party("a/deployment/a4", down), party("a/deployment/a5", down), party("a/deployment/a6", down)}
	hosts := []string{"a.example.com", "b.example.com", "c.example.com", "d.example.com"}
	for _, c := range []struct {
		name       string
		group      GroupFacts
		zh, ja, en string
	}{
		{"都没就绪", GroupFacts{Check: CoGroupCheckTogether, Alike: true, Parties: []GroupParty{party("crm/deployment/contacts", down), party("pay/deployment/billing", down), party("media/service/gallery@prod", down)}},
			"contacts、billing、gallery 没就绪；多半是同一个原因，源头还不知道", "contacts、billing、gallery が準備未完了", "contacts, billing, gallery not ready; probably one cause"},
		{"毛病不一样", GroupFacts{Check: CoGroupCheckTogether, Parties: []GroupParty{party("crm/deployment/contacts", down), party("pay/deployment/billing", down), party("shop/deployment/catalog", killed)}, Hosts: hosts[:1]},
			"contacts、billing 没就绪，catalog 内存超限被终止，a.example.com 从外面打不开；毛病不一样，可能是同一个原因，也可能是碰巧", "catalog がメモリ超過で強制終了", "catalog out of memory and killed; a.example.com can’t be opened"},
		{"名字写不下", GroupFacts{Check: CoGroupCheckTogether, Alike: true, Parties: many, Hosts: hosts},
			"a1、a2、a3、a4、a5 等 6 个没就绪，a.example.com 等 4 个网址从外面打不开；", "など 6 件が準備未完了", "(6 in total) not ready"},
		{"写不下时每一类至少写一个", GroupFacts{Check: CoGroupCheckTogether, Parties: append(append([]GroupParty{}, many...), party("b/deployment/z", killed))},
			"a1、a2、a3、a4 等 6 个没就绪，z 内存超限被终止；", "", ""},
		{"两个命名空间里同名的带上命名空间", GroupFacts{Check: CoGroupCheckTogether, Alike: true, Parties: []GroupParty{party("shop/deployment/api", down), party("pay/deployment/api", down), party("pay/deployment/web", down)}},
			"shop/api、pay/api、web 没就绪；", "", ""},
		{"后来又牵连进来的写在前面", GroupFacts{Check: CoGroupCheckTogether, Alike: true, Parties: []GroupParty{party("a/deployment/a1", down), added(party("a/deployment/elm", down)), party("a/deployment/a2", down)}},
			"又多了 elm 没就绪；先前说过的 a1、a2；多半", "追加：elm が準備未完了", "Now also: elm not ready; told before: a1, a2"},
		{"有的好了", GroupFacts{Check: CoGroupCheckTogether, Recovered: 2, Parties: []GroupParty{good(party("a/deployment/a1", down)), party("crm/deployment/contacts", killed), good(party("a/deployment/a2", down))}},
			"contacts 内存超限被终止，还没好，已经 22 分钟；一起坏的另外 2 个好了", "まだ直っていません（22 分経過）", "contacts out of memory and killed: still not fixed after 22 min"},
		{"共同的数据库在出错", GroupFacts{Check: CoGroupCheckDependency, Shared: db, Alike: true, Call: &GroupCall{Failing: true, Now: 55.2, Usual: 0}, Parties: []GroupParty{party("shop/service/cart@prod", aiops.TroubleFailing), party("pay/service/billing@prod", aiops.TroubleFailing)}},
			"55% 的调用失败，平时 0%；cart、billing 请求失败", "呼び出しの 55% が失敗、普段は 0%", "55% of calls fail, usually 0%"},
		{"共同的数据库变慢", GroupFacts{Check: CoGroupCheckDependency, Shared: db, Alike: true, Call: &GroupCall{Now: 243, Usual: 6.1}, Parties: []GroupParty{party("shop/service/cart@prod", slow)}},
			"调它一次 243 毫秒，平时 6.1 毫秒；cart 变慢", "", ""},
		{"共同的入口：标题写过几个网址，这里写是哪几个", GroupFacts{Check: CoGroupCheckEntry, Alike: true, Shared: &aiops.SharedObject{Kind: "deployment", Namespace: "edge", Name: "tunnel", Source: true}, Parties: []GroupParty{party("edge/deployment/tunnel", down)}, Hosts: hosts},
			"a.example.com、b.example.com、c.example.com 等 4 个", "", ""},
		{"共同的入口：组件自己为什么断", GroupFacts{Check: CoGroupCheckEntry, Alike: true, Shared: &aiops.SharedObject{Kind: "deployment", Namespace: "edge", Name: "tunnel", Source: true}, Parties: []GroupParty{party("edge/deployment/tunnel", killed)}, Hosts: hosts[:2]},
			"tunnel 内存超限被终止，a.example.com、b.example.com", "", ""},
		{"以前落库的只有几个对象", GroupFacts{Check: CoGroupCheckTogether, Targets: []string{"crm/deployment/contacts", "pay/deployment/billing"}},
			"contacts、billing；多半是同一个原因，源头还不知道", "", ""},
	} {
		f := SummaryFacts{Code: SummaryGroup, Count: len(c.group.Parties), Group: &c.group, At: at, Since: at.Add(-22 * time.Minute)}
		for lang, want := range map[wording.Language]string{wording.Chinese: c.zh, wording.Japanese: c.ja, wording.English: c.en} {
			if got := f.Text(wording.Of(lang)); !strings.Contains(got, want) {
				t.Errorf("%s（%s）：得 %q，该有 %q", c.name, lang, got, want)
			}
		}
		if said := f.SaysWho(); said != (c.group.Recovered > 0) {
			t.Errorf("%s：自己写了是谁 = %v", c.name, said)
		}
	}
}

// 再提醒一次时不分哪几处是后来的
func TestOneCauseText_Reminder(t *testing.T) {
	f := SummaryFacts{Code: SummaryGroup, Group: &GroupFacts{Check: CoGroupCheckTogether, Alike: true, Parties: []GroupParty{party("a/deployment/a1", aiops.TroubleDown), added(party("a/deployment/elm", aiops.TroubleDown))}}}
	if got := f.StillBad(wording.Of(wording.Chinese), "40 分钟"); got != "还没好，已经 40 分钟：a1、elm 没就绪；多半是同一个原因，源头还不知道" {
		t.Error(got)
	}
	if !f.Group.Parties[1].Added {
		t.Error("改了传进来的那一份")
	}
}

// 第一次说的时候已经好了一个：算在几个里，也写是谁
func TestOneCauseText_OneAlreadyBack(t *testing.T) {
	back := party("ops/deployment/kapok", aiops.TroubleDown)
	back.Good = true
	f := SummaryFacts{Code: SummaryGroup, Count: 3, Group: &GroupFacts{Check: CoGroupCheckTogether, Parties: []GroupParty{party("shop/deployment/ginkgo", aiops.TroubleDown), party("web/service/cedar@prod", aiops.TroubleFailing), back}}}
	if got := f.Text(wording.Of(wording.Chinese)); got != "ginkgo 没就绪，cedar 请求失败，kapok 已经好了；毛病不一样，可能是同一个原因，也可能是碰巧" {
		t.Error(got)
	}
}

// 都好了的那一句：哪几个、一共坏了多久、受影响的另外几个
func TestOneCauseOver(t *testing.T) {
	parties := []GroupParty{party("crm/deployment/contacts", aiops.TroubleDown), party("pay/deployment/billing", aiops.TroubleDown)}
	for _, c := range []struct {
		name  string
		group GroupFacts
		more  int
		left  []string
		want  string
	}{
		{"同一分钟一起坏的", GroupFacts{Check: CoGroupCheckTogether, Parties: parties}, 0, nil, "一起坏的 2 个应用都好了：contacts、billing，一共坏了 30 分钟"},
		{"还有受影响的", GroupFacts{Check: CoGroupCheckTogether, Parties: parties}, 3, nil, "一起坏的 2 个应用都好了：contacts、billing，一共坏了 30 分钟，受影响的另外 3 个也好了"},
		{"还有没好的", GroupFacts{Check: CoGroupCheckTogether, Parties: parties}, 3, []string{"shop/service/gw"}, "一起坏的 2 个应用都好了：contacts、billing，一共坏了 30 分钟，还没好的：服务 shop/gw"},
		{"同一个应用的服务还没好：不说它好了", GroupFacts{Check: CoGroupCheckTogether, Parties: append([]GroupParty{party("shop/deployment/gw", aiops.TroubleDown)}, parties...)}, 0, []string{"shop/service/gw@prod"}, "一起坏的 2 个应用都好了：contacts、billing，一共坏了 30 分钟，还没好的：服务 shop/gw"},
		{"共同的数据库", GroupFacts{Check: CoGroupCheckDependency, Shared: &aiops.SharedObject{Kind: aiops.SharedDatabase, Name: "mysql:orders"}, Parties: parties}, 0, nil, "数据库 mysql:orders 拖坏的 2 个服务都好了：contacts、billing，一共坏了 30 分钟"},
		{"共同的入口", GroupFacts{Check: CoGroupCheckEntry, Shared: &aiops.SharedObject{Kind: "deployment", Namespace: "edge", Name: "tunnel"}, Hosts: []string{"a.example.com"}, HostsBack: []string{"b.example.com"}}, 0, nil, "Deployment edge/tunnel 好了，2 个网址从外面又打得开了，一共坏了 30 分钟"},
	} {
		f := SummaryFacts{Code: SummaryGroupRecovered, Group: &c.group, LastedSeconds: 1800, Together: c.more, Left: c.left}
		if got := f.Text(wording.Of(wording.Chinese)); got != c.want || !f.SaysWho() || !f.Recovers() {
			t.Errorf("%s：得 %q", c.name, got)
		}
	}
}
