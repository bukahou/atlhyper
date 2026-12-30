package machines

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
)

// 外面的服务跑在哪几台上：两台上的是一个服务；挪走了的一小时后不再算；机器一停就算在它头上，回来了就不算
func TestOutsideServices(t *testing.T) {
	r := newSilenceRig(t, "docker-01", "docker-02")
	row := func(name string, machines ...string) apm.APMService {
		return apm.APMService{Namespace: "_outside.shop", Name: name, Environment: "prod", Machines: machines, LatestSpanUnixNano: r.now.UnixNano()}
	}
	enrich := func(rows ...apm.APMService) string {
		snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: rows}}
		r.s.EnrichSnapshot("c1", snap)
		out := ""
		for _, s := range snap.OTel.OutsideServices {
			out += fmt.Sprintf("%s%v%t ", s.Name, s.Machines, s.MachineQuiet)
		}
		return out
	}
	want := func(when, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s：%s，要 %s", when, got, want)
		}
	}
	inCluster := apm.APMService{Namespace: "shop", Name: "checkout", LatestSpanUnixNano: r.now.UnixNano()}
	want("集群里的不在里面", enrich(inCluster, row("ledger", "docker-02", "docker-01"), row("stock", "docker-01")), "ledger[docker-01 docker-02]false stock[docker-01]false ")

	r.quiet["docker-02"] = true
	r.run(time.Minute)
	want("刚停一分钟", enrich(row("ledger", "docker-01", "docker-02")), "ledger[docker-01 docker-02]false stock[docker-01]false ")
	r.run(time.Minute)
	if len(r.s.Episodes()) != 0 {
		t.Fatal("还没到算没有声音的时候")
	}
	want("停了两分钟，还没算没有声音", enrich(row("ledger", "docker-01")), "ledger[docker-01 docker-02]true stock[docker-01]false ")
	r.run(10 * time.Minute)
	want("算没有声音了", enrich(), "ledger[docker-01 docker-02]true stock[docker-01]false ")
	r.quiet["docker-02"] = false
	r.run(time.Minute)
	want("又有声音了", enrich(), "ledger[docker-01 docker-02]false stock[docker-01]false ")
	r.run(2 * time.Hour)
	want("只剩 docker-01 上的在来", enrich(row("ledger", "docker-01")), "ledger[docker-01]false stock[docker-01]false ")
	r.now = r.now.Add(appsKept)
	r.run(time.Minute)
	want("七天没有请求的忘掉", enrich(row("ledger", "docker-01")), "ledger[docker-01]false ")

	r.restart()
	r.quiet["docker-01"] = true
	r.run(3 * time.Minute)
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{KnownServiceEnvs: []apm.KnownServiceEnv{{Namespace: "_outside.shop", Name: "ledger", Environment: "prod"}, {Namespace: "shop", Name: "checkout"}}}}
	r.s.EnrichSnapshot("c1", snap)
	if got := snap.OTel.OutsideServiceOf(apm.ServiceRef{Namespace: "_outside.shop", Name: "ledger", Environment: "prod"}); got == nil || !got.MachineQuiet || len(snap.OTel.OutsideServices) != 1 {
		t.Errorf("主控重启之后不知道在哪一台上，有机器没有声音时宁可不说：%+v", snap.OTel.OutsideServices)
	}
}

// 网页上认外面的服务用的那个写法，与这里的是同一个
func TestOutsideNamespace_SameInWebUI(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "atlhyper_web", "src", "ui", "services", "outside.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), `OUTSIDE_NAMESPACE = "`+machine.OutsideNamespace+`"`) || !strings.Contains(string(source), "${OUTSIDE_NAMESPACE}.") || machine.OutsideNamespaceOf("shop") != machine.OutsideNamespace+".shop" {
		t.Error("网页与主控认外面的服务，写法不一样了")
	}
}
