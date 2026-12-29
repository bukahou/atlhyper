package main

import (
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/tools/bigcluster/kubeapi"
	"AtlHyper/tools/bigcluster/telemetry"
	"AtlHyper/tools/bigcluster/world"
)

const (
	clusterID = "bigcluster"
	// placeholder 本机这一次运行用的假凭证，进程退出就没了
	placeholder = "bigcluster-placeholder-not-a-real-secret"
	stepEvery   = 5 * time.Second
	// minFreeMB 可用内存少于它就不跑
	minFreeMB = 5000
)

// limits 一个子进程的上限
type limits struct {
	goMB, hardMB int
	cpus         float64
}

type options struct {
	size              world.Size
	flavor            world.Flavor
	agentEnv          []string // 另给 Agent 的环境变量
	traced            int      // 有几个服务在报链路；0 = 不带遥测
	warmup, measure   time.Duration
	interval          time.Duration
	agent, controller limits
	outDir            string
	pages             bool
}

func parseOptions(args []string) (options, error) {
	var o options
	f := flag.NewFlagSet("run", flag.ContinueOnError)
	f.IntVar(&o.size.Nodes, "nodes", 50, "节点数")
	f.IntVar(&o.size.PodsPerNode, "pods-per-node", 20, "每个节点几个 Pod")
	f.IntVar(&o.size.Services, "services", 0, "K8s Service 的个数（0 = 每个工作负载一个）")
	f.IntVar(&o.size.OldReplicaSets, "old-replicasets", 0, "每个 Deployment 留几个旧 ReplicaSet（0 = 4）")
	f.IntVar(&o.size.PodChangesPerMinute, "pod-changes", 0, "每分钟换掉几个 Pod（0 = Pod 数 / 500）")
	f.IntVar(&o.size.EventsPerMinute, "events", 0, "每分钟几条 K8s 事件（0 = Pod 数 / 200）")
	f.IntVar(&o.traced, "traced", 0, "几个服务在报链路（0 = 不带遥测）")
	f.DurationVar(&o.warmup, "warmup", 40*time.Second, "起来之后先跑多久再量")
	f.DurationVar(&o.measure, "measure", 90*time.Second, "量多久")
	f.DurationVar(&o.interval, "interval", 10*time.Second, "Agent 多久采一轮")
	f.IntVar(&o.agent.goMB, "agent-gomemlimit", 2500, "Agent 的 GOMEMLIMIT（MiB；0 = 不设），默认值只为保护本机")
	f.IntVar(&o.controller.goMB, "controller-gomemlimit", 2500, "主控的 GOMEMLIMIT（MiB；0 = 不设），默认值只为保护本机")
	f.IntVar(&o.agent.hardMB, "agent-limit", 0, "Agent 的内存上限（MiB，超过就被杀，与容器一样；要 systemd）；0 = 不限")
	f.IntVar(&o.controller.hardMB, "controller-limit", 0, "主控的内存上限（MiB）；0 = 不限")
	f.Float64Var(&o.controller.cpus, "controller-cpus", 0, "主控最多用几个核；0 = 不限")
	f.BoolVar(&o.pages, "pages", true, "量完之后要一遍页面接口")
	f.StringVar(&o.outDir, "out", "", "日志、库文件与剖析放哪（空 = 临时目录，跑完删掉）")
	return o, f.Parse(args)
}

func run(args []string) error {
	o, err := parseOptions(args)
	if err != nil {
		return err
	}
	if free := availableMB(); free < minFreeMB {
		return fmt.Errorf("可用内存只有 %d MiB，不到 %d，不跑", free, minFreeMB)
	}
	if o.outDir == "" {
		if o.outDir, err = os.MkdirTemp("", "bigcluster-"); err != nil {
			return err
		}
		defer os.RemoveAll(o.outDir)
	} else if err := os.MkdirAll(o.outDir, 0o755); err != nil {
		return err
	}
	r := &runner{options: o}
	defer r.stop()
	if err := r.start(); err != nil {
		return err
	}
	return r.measureAndReport(os.Stdout)
}

// runner 一次运行：假接口与中继在自己进程里，Agent 与主控各一个子进程
type runner struct {
	options
	world                   *world.World
	api                     *kubeapi.Server
	relay                   *relay
	servers                 []*httptest.Server
	agentProc, master       *child
	agentDebug, masterDebug string
	masterWeb               string
	stopWatch               chan struct{}
	databasePath            string
}

func (r *runner) start() error {
	began := time.Now()
	r.world = world.NewFlavored(r.size, r.flavor, began)
	r.api = kubeapi.NewServer(r.world)
	fmt.Printf("造好集群用了 %s\n", time.Since(began).Round(time.Millisecond))
	ports, err := freePorts(5)
	if err != nil {
		return err
	}
	web, sdk := ports[0], ports[1]
	r.masterWeb, r.masterDebug, r.agentDebug = "http://"+web, "http://"+ports[2], "http://"+ports[3]
	r.databasePath = filepath.Join(r.outDir, "db", "master.db")
	if err := os.MkdirAll(filepath.Dir(r.databasePath), 0o755); err != nil {
		return err
	}
	_, webPort, _ := net.SplitHostPort(web)
	_, sdkPort, _ := net.SplitHostPort(sdk)
	if r.master, err = startChild("master", filepath.Join(r.outDir, "master.log"), []string{
		"MASTER_GATEWAY_PORT=" + webPort, "MASTER_AGENTSDK_PORT=" + sdkPort, "MASTER_DB_PATH=" + r.databasePath, "MASTER_AGENT_AUTH_MODE=off",
		"MASTER_JWT_SECRET=" + placeholder, "MASTER_ENCRYPTION_KEY=" + placeholder, "MASTER_ADMIN_USERNAME=admin", "MASTER_ADMIN_PASSWORD=" + placeholder,
		debugAddrEnv + "=" + ports[2], "HOME=" + r.outDir,
	}, r.controller); err != nil {
		return err
	}
	if err := waitFor(r.master, r.masterDebug+"/processing", r.masterWeb+"/api/v2/about"); err != nil {
		return err
	}
	var extra func(time.Time) *cluster.OTelSnapshot
	switch {
	case r.flavor.Name != "":
		extra = func(now time.Time) *cluster.OTelSnapshot { return telemetry.Installed(r.world, r.traced, now) }
	case r.traced > 0:
		extra = func(now time.Time) *cluster.OTelSnapshot { return telemetry.Build(r.world, r.traced, now) }
	}
	target, _ := url.Parse("http://" + sdk)
	r.relay = newRelay(r.api, target, extra)
	if r.flavor.Name != "" {
		r.relay.stored = &r.flavor
	}
	apiServer, relayServer := httptest.NewServer(r.api), httptest.NewServer(r.relay)
	r.servers = []*httptest.Server{apiServer, relayServer}
	kubeconfig := filepath.Join(r.outDir, "kubeconfig")
	if err := os.WriteFile(kubeconfig, fmt.Appendf(nil, "apiVersion: v1\nkind: Config\nclusters: [{name: fake, cluster: {server: %q}}]\ncontexts: [{name: fake, context: {cluster: fake, user: fake}}]\ncurrent-context: fake\nusers: [{name: fake, user: {}}]\n", apiServer.URL), 0o600); err != nil {
		return err
	}
	r.agentProc, err = startChild("agent", filepath.Join(r.outDir, "agent.log"), append([]string{
		"AGENT_KUBECONFIG=" + kubeconfig, "KUBECONFIG=" + kubeconfig, "AGENT_MASTER_URL=" + relayServer.URL, "AGENT_MASTER_TOKEN=" + placeholder, "AGENT_CLUSTER_ID=" + clusterID,
		"AGENT_HEALTH_ADDR=" + ports[4], "AGENT_PROBE_INTERVAL=24h", "AGENT_SNAPSHOT_INTERVAL=" + r.interval.String(),
		debugAddrEnv + "=" + ports[3], "HOME=" + r.outDir,
	}, r.agentEnv...), r.agent)
	if err != nil {
		return err
	}
	r.stopWatch = make(chan struct{})
	go r.agentProc.watch(r.stopWatch)
	go r.master.watch(r.stopWatch)
	go func() {
		last := time.Now()
		for {
			select {
			case <-r.stopWatch:
				return
			case now := <-time.After(stepEvery):
				r.api.Step(now, now.Sub(last))
				last = now
			}
		}
	}()
	return waitFor(r.agentProc, r.agentDebug+"/debug/pprof/cmdline")
}

func (r *runner) stop() {
	if r.stopWatch != nil {
		close(r.stopWatch)
	}
	for _, c := range []*child{r.agentProc, r.master} {
		if c != nil {
			c.stop()
		}
	}
	for _, s := range r.servers {
		s.CloseClientConnections()
		s.Close()
	}
}

// waitFor 等到几个地址都答了（什么状态都行），最多 30 秒
func waitFor(c *child, urls ...string) error {
	client := http.Client{Timeout: time.Second}
	deadline := time.Now().Add(30 * time.Second)
	for _, u := range urls {
		for {
			if err := c.exited(); err != nil {
				return err
			}
			if resp, err := client.Get(u); err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s 等了 30 秒还没起来（日志 %s）", c.name, c.log.Name())
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	return nil
}

func freePorts(n int) ([]string, error) {
	var out []string
	for range n {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		defer l.Close()
		out = append(out, l.Addr().String())
	}
	return out, nil
}
