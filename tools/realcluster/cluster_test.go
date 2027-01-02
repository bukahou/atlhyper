//go:build realcluster

// Package realcluster 在一个真的 k3s 上看一遍：装好的 AtlHyper 说的数，与真的发出去的请求对不对得上。
//
// 集群由 up.sh 装好（入口三选一），这里只经三处看：主控的接口（与页面读的是同一份）、发请求的那个 Pod、kubectl。
// 只在流水线的机器上跑：
//
//	tools/realcluster/up.sh traefik
//	go test -tags realcluster -count=1 -timeout 40m -v ./tools/realcluster -entry traefik
package realcluster

import (
	"flag"
	"fmt"
	"math"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

var entry = flag.String("entry", "", "集群里装的是哪一种入口：traefik、ingress-nginx、cilium；machine 是没有入口、测外面的机器的那一种（machine_test.go），machine-1 这样写的只跑第 1 份；traefik-old 这样写的只有 Station 照以前的清单装")

// entryKind 哪一种入口。以 -old 结尾的 Station 照以前的清单装：官方采集器的镜像，配置与账号先写成文件。
// 换了程序、清单还没有换的集群就是这样跑的
func entryKind() (kind string, oldStation bool) { return strings.CutSuffix(*entry, "-old") }

// outsidePart 是不是测外面的机器的那一种、第几份；没有分份的 part 是空的
func outsidePart() (part string, ok bool) {
	kind, part, _ := strings.Cut(*entry, "-")
	return part, kind == "machine"
}

// 发出去的请求：每个域名几个，其中几个慢的（0.7 秒）、几个失败的（500）
var sent = map[string]struct{ count, slow, fail int }{
	"web":     {count: 600, slow: 60, fail: 30},
	"api":     {count: 300},
	"search":  {count: 1000},
	"relayed": {count: 200},
}

// kinds 每种入口在体检里叫什么，耗时是不是只分很少几档
var kinds = map[string]struct {
	name   string
	coarse bool
}{
	"traefik":       {name: "Traefik", coarse: true},
	"ingress-nginx": {name: "ingress-nginx"},
	"cilium":        {name: "Cilium"},
}

func TestRealCluster(t *testing.T) {
	if _, outside := outsidePart(); outside {
		t.Skip("这一个集群给 TestOutsideMachine 用")
	}
	entry, oldStation := entryKind()
	kind, ok := kinds[entry]
	if !ok {
		t.Fatalf("-entry %q 不认得", entry)
	}
	c := connect(t, "real-"+entry)
	defer func() {
		if t.Failed() {
			t.Logf("环境体检最后的样子：\n%s", c.environment(t))
		}
	}()

	defer logCosts(t)
	if entry == "ingress-nginx" && !t.Run("没开指标时体检给出命令，照着跑一遍就开了", func(t *testing.T) { turnOnNginx(t, c) }) {
		return
	}
	if !t.Run("入口抓得到了", func(t *testing.T) {
		eventually(t, 6*time.Minute, func() error {
			row, err := c.environment(t).fine(model.EnvironmentIngress)
			if err == nil && !slices.Contains([]string{model.EnvIngressOK, model.EnvIngressQuiet}, row.Text.Code) {
				err = fmt.Errorf("%+v", row.Text)
			}
			return err
		})
	}) {
		return
	}
	used := t.Run("用一下 Redis", func(t *testing.T) { useRedis(t, c) })
	if !t.Run("发请求", func(t *testing.T) { sendAll(t, c) }) {
		return
	}
	if used { // 与下面一步等的是同一段时间
		t.Run("中间件：Redis 的数与它自己说的一样，要密码的说要密码，一主一从合成一套", func(t *testing.T) { middlewareNumbers(t, c) })
	}
	t.Run("中间件：说得出谁在用单个的 Redis", func(t *testing.T) { middlewareUsers(t, c) })
	t.Run("入口的请求数、失败、耗时与发出去的一样，后端认得出", func(t *testing.T) { entryNumbers(t, c, kind.coarse) })
	t.Run("服务：按比例送的乘得回来，转过来的不记成采集器", func(t *testing.T) { services(t, c) })
	t.Run("环境体检", func(t *testing.T) { environment(t, c, kind.name, kind.coarse) })
	t.Run("节点、容器、日志、探测、集群底层", func(t *testing.T) { restOfThePages(t, c) })
	t.Run("没有误报的事件", func(t *testing.T) {
		for _, i := range c.incidents(t) {
			if !i.on("web") { // 只有 web 真的失败过、真的慢
				t.Errorf("误报：%+v", i)
			}
		}
	})
	t.Run("一个入口全在失败时报得出来，只报它", func(t *testing.T) { failing(t, c) })
	t.Run("AtlHyper 自己没有重启，用了多少内存", func(t *testing.T) { ownPods(t) })
	var via map[string]map[string]string
	t.Run("应用先交给本节点的 Agent，是哪个 Pod 认得对", func(t *testing.T) { via = viaAgent(t, c) })
	t.Run("不是这台节点上来的连不进去", refusesOutside)
	t.Run("正常重启 Station，收到的一条不少，应用照常送的也不少", func(t *testing.T) { restartWhileSending(t, c) })
	t.Run("改成直接送 Station，写进库里的一个字不差", func(t *testing.T) {
		if via == nil {
			t.Skip("经过 Agent 的那一次没有数据")
		}
		if oldStation {
			t.Skip("以前的清单是手工换上去的，helm 升级不肯盖掉它；直接送由现在的写法那几份测")
		}
		sameWhenSentDirectly(t, c, via)
	})
	if entry == "traefik" && !oldStation { // 与入口无关，一个集群上试就够
		t.Run("打开节点的盘的健康：读盘的起得来，读不到的说得出为什么", func(t *testing.T) { nodeDisksRead(t, c) })
	}
	if entry == "ingress-nginx" { // up.sh 里这一种的主库是集群外的 MySQL
		t.Run("主库在自己的 MySQL 里：不占卷，重启主控之后账号与事件都还在", func(t *testing.T) { ownDatabase(t, c) })
	}
}

// turnOnNginx ingress-nginx 默认不开指标：体检要说出来，给的那一行要真的跑得通、跑完就有数
func turnOnNginx(t *testing.T, c *client) {
	var how *model.EnvironmentHow
	eventually(t, 6*time.Minute, func() error {
		it, err := c.environment(t).item(model.EnvironmentIngress)
		if err != nil {
			return err
		}
		if it.Why.Code != model.EnvIngressNoMetrics || it.How == nil || it.How.Kind != model.EnvironmentHowCommand {
			return fmt.Errorf("为什么 %+v，怎么开 %+v", it.Why, it.How)
		}
		how = it.How
		return nil
	})
	t.Logf("照着跑：%s", how.Code)
	if out, err := exec.Command("bash", "-c", how.Code+" --wait --timeout 5m").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func sendAll(t *testing.T, c *client) {
	t.Cleanup(func() { c.sentAt = time.Now() })
	for name, s := range sent {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := c.send(t, "http://"+name+".shop.test", s.count, s.slow, s.fail)
			if got["200"] != s.count-s.fail || got["500"] != s.fail {
				t.Fatalf("要 %+v，收到的回应 %v", s, got)
			}
		})
	}
}

func entryNumbers(t *testing.T, c *client, coarse bool) {
	eventually(t, 10*time.Minute, func() error {
		var view model.SLODomainsResponseV2
		if err := c.get("/api/v2/slo/domains/v2", &view, "time_range", "1h"); err != nil {
			return err
		}
		for name, s := range sent {
			host := name + ".shop.test"
			i := slices.IndexFunc(view.Domains, func(d model.DomainSLOResponseV2) bool { return d.Domain == host })
			if i < 0 {
				return fmt.Errorf("没有域名 %s", host)
			}
			if err := sameAsSent(&view.Domains[i], "shop/"+name, s.count, s.fail); err != nil {
				return fmt.Errorf("%s：%w", host, err)
			}
			if name != "web" {
				continue
			}
			// 十个里有一个 0.7 秒的：P95 落在有它的那一格里
			low, high := 500, 1000
			if coarse {
				low, high = 300, 1200
			}
			if m := view.Domains[i].Summary; m.P95Latency <= low || m.P95Latency > high || m.P95Estimated != coarse {
				return fmt.Errorf("P95 %d 毫秒，估的 %v", m.P95Latency, m.P95Estimated)
			}
		}
		return nil
	})
}

func sameAsSent(d *model.DomainSLOResponseV2, backend string, count, fail int) error {
	if len(d.Services) != 1 || d.Services[0].ServiceKey != backend {
		return fmt.Errorf("后端 %+v，应为 %s", d.Services, backend)
	}
	m := d.Summary
	if m == nil {
		return fmt.Errorf("还没有请求")
	}
	// 多出来的几个是探测：抓取与探测的时刻对不齐，扣得不会一个不差
	if off := math.Abs(float64(m.TotalRequests) - float64(count)); off > max(6, float64(count)/50) {
		return fmt.Errorf("请求 %d 个，发了 %d 个", m.TotalRequests, count)
	}
	if m.BadRequests != int64(fail) {
		return fmt.Errorf("失败 %d 个，发了 %d 个", m.BadRequests, fail)
	}
	return nil
}

func services(t *testing.T, c *client) {
	eventually(t, 5*time.Minute, func() error {
		var view model.ServiceListView
		from, to := c.sentAt.Add(-10*time.Minute), time.Now()
		if err := c.get("/api/v2/observe/services", &view, "from", from.UTC().Format(time.RFC3339), "to", to.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
		rows := tracedServices(view)
		for name, s := range sent {
			i := slices.IndexFunc(rows, func(r model.ServiceRow) bool { return r.Name == name })
			if i < 0 {
				return fmt.Errorf("没有服务 %s", name)
			}
			row := rows[i]
			want := float64(s.count)
			if name == "api" { // 没有失败也不慢的那些，web 都再调它一次
				want += float64(sent["web"].count - sent["web"].slow - sent["web"].fail)
			}
			allowed := 0.05
			if name == "search" { // 只送来十分之一：乘回来的有出入
				allowed = 0.35
			}
			if got := row.RPS * to.Sub(from).Seconds(); math.Abs(got-want) > want*allowed+10 { // 探测也算在里面
				return fmt.Errorf("%s 约 %.0f 个请求，发了 %.0f 个", name, got, want)
			}
			if (row.Sampling != nil) != (name == "search") {
				return fmt.Errorf("%s 的比例说明：%+v", name, row.Sampling)
			}
			if row.K8s != nil && row.K8s.Workload != name {
				return fmt.Errorf("%s 记成跑在 %+v", name, *row.K8s)
			}
		}
		return nil
	})
}

func environment(t *testing.T, c *client, entryName string, coarse bool) {
	eventually(t, 5*time.Minute, func() error {
		check := c.environment(t)
		if len(check.Todo) > 0 || len(check.Unknown) > 0 {
			return fmt.Errorf("不该有要做的、说不出来的：%+v %+v", check.Todo, check.Unknown)
		}
		for key, code := range map[string]string{
			model.EnvironmentIngress:        model.EnvIngressOK,
			model.EnvironmentLogs:           model.EnvLogsContainers,
			model.EnvironmentTraces:         model.EnvTracesOK,
			model.EnvironmentContainerUsage: model.EnvUsageOK,
			model.EnvironmentNodeMetrics:    model.EnvNodesOK,
			model.EnvironmentProbes:         model.EnvProbesOK,
			model.EnvironmentStation:        model.EnvStationOK,
			model.EnvironmentK8s:            model.EnvK8sOK,
		} {
			row, err := check.fine(key)
			if err != nil {
				return err
			}
			if row.Text.Code != code {
				return fmt.Errorf("%s：%+v，应为 %s", key, row.Text, code)
			}
			if key == model.EnvironmentIngress && fmt.Sprint(row.Text.Params["backends"], row.Text.Params["kinds"]) != fmt.Sprintf("%d [%s]", len(sent), entryName) {
				return fmt.Errorf("入口：%+v", row.Text.Params)
			}
		}
		for key, code := range map[string]string{
			model.EnvironmentEtcd:    model.EnvEtcdDatastore, // k3s 不用 etcd
			model.EnvironmentVolumes: model.EnvVolumesDisk,   // k3s 自带的本地存储报的是整块盘的用量
		} {
			if row, err := check.absent(key); err != nil || row.Text.Code != code {
				return fmt.Errorf("%s 应写在「本来就没有」里：%+v %v", key, row.Text, err)
			}
		}
		if it, err := check.item(model.EnvironmentSampled); err != nil || fmt.Sprint(it.About["services"]) != "[search]" {
			return fmt.Errorf("按比例送的：%+v %v", it, err)
		}
		if it, err := check.item(model.EnvironmentNoPodInfo); err != nil || fmt.Sprint(it.About["services"]) != "[relayed]" {
			return fmt.Errorf("说不出在哪个 Pod 的：%+v %v", it, err)
		}
		if _, err := check.item(model.EnvironmentIngressCoarse); (err == nil) != coarse {
			return fmt.Errorf("P95 是不是估的那一行：%v", err)
		}
		if it, err := check.item(model.EnvironmentIngressBackends); err == nil {
			return fmt.Errorf("不该有认不出的后端：%+v", it)
		}
		return nil
	})
	t.Logf("\n%s", c.environment(t))
}

func restOfThePages(t *testing.T, c *client) {
	eventually(t, 5*time.Minute, func() error {
		var machines model.MachineRows
		if err := c.get("/api/v2/observe/machines", &machines); err != nil {
			return err
		}
		inside := slices.DeleteFunc(machines.Rows, func(r model.MachineRow) bool { return r.Outside })
		if len(inside) != 1 || !slices.ContainsFunc(inside[0].Gauges.Items, func(g model.NodeGauge) bool { return g.Key == model.GaugeCPU && g.Value > 0 }) {
			return fmt.Errorf("机器：%+v", inside)
		}

		var pods struct {
			Data []model.PodItem `json:"data"`
		}
		if err := c.get("/api/v2/pods", &pods, "namespace", "shop"); err != nil {
			return err
		}
		if len(pods.Data) != 6 {
			return fmt.Errorf("shop 里有 %d 个 Pod，应有 6 个", len(pods.Data))
		}
		for _, p := range pods.Data {
			if p.MemoryText == "" {
				return fmt.Errorf("%s 没有内存用量", p.Name)
			}
		}

		var logs struct {
			Data struct {
				Total int64 `json:"total"`
			} `json:"data"`
		}
		if err := c.post("/api/v2/observe/logs/query", map[string]any{"cluster_id": c.cluster, "namespace": "shop", "since": "30m", "limit": 5}, &logs); err != nil {
			return err
		}
		if want := int64(sent["web"].count + sent["api"].count); logs.Data.Total < want { // 每个请求打一行
			return fmt.Errorf("shop 的日志 %d 条，至少该有 %d 条", logs.Data.Total, want)
		}

		var entries model.SLODomainsResponseV2
		if err := c.get("/api/v2/slo/domains/v2", &entries); err != nil {
			return err
		}
		probed := 0
		for _, d := range entries.Domains {
			if d.Probe == nil {
				continue
			}
			if probed++; d.Probe.State != model.ProbeStateOK {
				return fmt.Errorf("%s 探测是 %s", d.Domain, d.Probe.State)
			}
		}
		if probed != len(sent) {
			return fmt.Errorf("探测了 %d 个网址，%+v", probed, entries.Probes)
		}

		var platform model.PlatformHealth
		if err := c.get("/api/v2/observe/platform", &platform); err != nil {
			return err
		}
		for _, row := range platform.Rows {
			if row.Key == model.PlatformRowEtcd || row.Tone == model.ToneCrit || row.Key == model.PlatformRowDatastore && row.Text.Code != model.PlatformDatastoreOK {
				return fmt.Errorf("集群底层：%+v", row)
			}
		}
		return nil
	})

	// 节点的文件系统只有真的盘：给每个 Pod、每个容器挂的不在里面
	const mounts = "SELECT uniqExact(Attributes['mountpoint']) FROM otel_metrics_gauge WHERE MetricName = 'node_filesystem_readonly' AND "
	if root := askStore(t, mounts+"Attributes['mountpoint'] = '/'"); root != 1 {
		t.Errorf("根目录有 %d 个", root)
	}
	if extra := askStore(t, mounts+"(Attributes['mountpoint'] LIKE '%/kubelet/%' OR Attributes['mountpoint'] LIKE '%/io.containerd.%')"); extra != 0 {
		t.Errorf("多看了给 Pod、容器挂的 %d 个", extra)
	}
}

// failing api 从现在起每个请求都失败：几分钟内要有它的事件，别的对象上不能跟着有
func failing(t *testing.T, c *client) {
	const total = 3000 // 五分钟
	go c.sendUntilClosed("http://api.shop.test", total)
	eventually(t, 6*time.Minute, func() error {
		list := c.incidents(t)
		if !slices.ContainsFunc(list, func(i incident) bool { return i.on("api") }) {
			return fmt.Errorf("还没有 api 的事件：%+v", list)
		}
		return nil
	})
	for _, i := range c.incidents(t) {
		t.Logf("事件：%+v", i)
		if !i.on("web") && !i.on("api") {
			t.Errorf("误报：%+v", i)
		}
	}
}

func ownPods(t *testing.T) {
	t.Logf("\n%s", kubectl(t, "top", "pod", "--namespace", "atlhyper", "--containers"))
	t.Logf("\n%s", kubectl(t, "get", "pod", "--all-namespaces", "--output", "wide"))
	restarts := kubectl(t, "get", "pod", "--namespace", "atlhyper", "--output",
		`jsonpath={range .items[*]}{range .status.containerStatuses[*]}{.name}={.restartCount}{"\n"}{end}{end}`)
	for _, line := range strings.Fields(restarts) {
		if !strings.HasSuffix(line, "=0") {
			t.Errorf("重启过：%s", line)
		}
	}
}
