//go:build realcluster

package realcluster

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// 外面的机器上的应用：容器里的 front 调裸机上的 orders，它再调集群里同名的那个 orders。
// 裸机上的那个自称就是集群里的那一个：命名空间、Pod、节点都照它的写
const (
	barePort   = "18080"
	frontPort  = "18081"
	outsideApp = "_outside.shop"
	sentOK     = 40
	sentSlow   = 6
	sentFail   = 10
)

// othersExporter 机器上本来就有的、不是我们装的 node-exporter：一个占着 9199 的服务与它的文件
const othersExporter = "node_exporter.service"

func othersFiles(t *testing.T) string {
	t.Helper()
	return shell(t, "sudo sha256sum /etc/systemd/system/"+othersExporter+" /usr/local/bin/node_exporter /var/lib/node_exporter/index.html && systemctl show --property=MainPID,ActiveState,ActiveEnterTimestamp "+othersExporter)
}

func (m *outsideMachine) installOthers(t *testing.T) {
	shell(t, `sudo mkdir -p /var/lib/node_exporter && echo 'someone else' | sudo tee /var/lib/node_exporter/index.html >/dev/null
printf '#!/bin/sh\nexec python3 -m http.server 9199 --bind 127.0.0.1 --directory /var/lib/node_exporter\n' | sudo tee /usr/local/bin/node_exporter >/dev/null
sudo chmod 755 /usr/local/bin/node_exporter
printf '[Service]\nExecStart=/usr/local/bin/node_exporter\n[Install]\nWantedBy=multi-user.target\n' | sudo tee /etc/systemd/system/`+othersExporter+` >/dev/null
sudo systemctl daemon-reload && sudo systemctl enable --quiet --now `+othersExporter)
	m.others = othersFiles(t)
}

// othersUntouched 别人的那个还是原来那个进程，文件一个没少、一个没改
func (m *outsideMachine) othersUntouched(t *testing.T) {
	t.Helper()
	if got := othersFiles(t); got != m.others {
		t.Errorf("机器上原来就有的 node-exporter 被动过：\n%s\n原来\n%s", got, m.others)
	}
	if got := shell(t, "curl --silent http://127.0.0.1:9199/index.html"); got != "someone else" {
		t.Errorf("它答的是 %q", got)
	}
}

func (m *outsideMachine) startApps(t *testing.T) {
	apps := m.detail(t).Apps
	if apps.Receiver == nil || apps.Receiver.HTTPPort != 4318 || apps.Receiver.GRPCPort != 4317 || apps.Receiver.DockerAddress == "" {
		t.Fatalf("报回来的口 %s", asJSON(apps))
	}
	// 只听本机与 Docker 的网桥：按这台机器在网络上的地址连不到
	node := kubectl(t, "get", "node", "--output", "jsonpath={.items[0].status.addresses[?(@.type==\"InternalIP\")].address}")
	for address, open := range map[string]bool{"127.0.0.1": true, apps.Receiver.DockerAddress: true, node: false} {
		err := exec.Command("curl", "--silent", "--max-time", "5", "--output", "/dev/null", "http://"+address+":4318/v1/traces").Run()
		if (err == nil) != open {
			t.Errorf("%s 的 4318 连得到 = %t", address, err == nil)
		}
	}

	kubectl(t, "apply", "--filename", "manifests/orders.yaml")
	kubectl(t, "rollout", "status", "deployment", "orders", "--namespace", "shop", "--timeout=120s")
	inCluster := "http://" + kubectl(t, "get", "service", "orders", "--namespace", "shop", "--output", "jsonpath={.spec.clusterIP}") + ":8080"
	// Pod 起来了，kube-proxy 晚一点才把 ClusterIP 指过去（它隔一会儿才同步一次），那之前连它会马上被拒绝
	eventually(t, time.Minute, func() error {
		if out, err := exec.Command("curl", "--silent", "--show-error", "--fail", "--max-time", "5", inCluster+"/healthz").CombinedOutput(); err != nil {
			return fmt.Errorf("经 ClusterIP 还连不到集群里的 orders：%v %s", err, out)
		}
		return nil
	})
	pod := kubectl(t, "get", "pod", "--namespace", "shop", "--selector", "app=orders", "--output", "jsonpath={.items[0].metadata.name}")
	m.bare = exec.Command("shop/shop")
	m.bare.Env = append(os.Environ(), "LISTEN=:"+barePort, "NEXT="+inCluster, "OTEL_SERVICE_NAME=orders", "OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4317",
		"OTEL_RESOURCE_ATTRIBUTES=service.namespace=shop,k8s.namespace.name=shop,k8s.deployment.name=orders,k8s.pod.name="+pod+",k8s.node.name="+node+",host.name="+node)
	if err := m.bare.Start(); err != nil {
		t.Fatal(err)
	}
	demoContainer(t, "demo-front", "", "--publish 127.0.0.1:"+frontPort+":8080", "--add-host=host.docker.internal:host-gateway", "--env OTEL_SERVICE_NAME=front",
		"--env OTEL_RESOURCE_ATTRIBUTES=service.namespace=shop", "--env OTEL_EXPORTER_OTLP_ENDPOINT=http://host.docker.internal:4317", "--env NEXT=http://host.docker.internal:"+barePort)
	eventually(t, time.Minute, func() error {
		return exec.Command("curl", "--silent", "--fail", "http://127.0.0.1:"+frontPort+"/healthz").Run()
	})
	m.sendToApps(t)
}

// sendToApps 从容器里的那个进来。/ok 一直调到集群里的 orders，路上哪一个连不到都回 502；/slow、/fail 在容器里的那个就回了。
// 回的不对当场停下：之后库里少了，就是进去了没有存到，不是没有进去
func (m *outsideMachine) sendToApps(t *testing.T) {
	t.Helper()
	for _, c := range []struct {
		path   string
		n      int
		status string
	}{{"/ok", sentOK, "200"}, {"/slow", sentSlow, "200"}, {"/fail", sentFail, "500"}} {
		for i := range c.n {
			out, err := exec.Command("curl", "--silent", "--show-error", "--max-time", "10", "--output", "/dev/null", "--write-out", "%{http_code}", "http://127.0.0.1:"+frontPort+c.path).CombinedOutput()
			if got := string(out); err != nil || got != c.status {
				t.Fatalf("第 %d 个 %s 回了 %s（%v），要 %s", i+1, c.path, got, err, c.status)
			}
		}
	}
}

func (m *outsideMachine) appsArrive(t *testing.T) {
	defer func() {
		if !t.Failed() {
			return
		}
		for _, args := range [][]string{{"get", "pods", "--output", "wide"}, {"describe", "pods", "--selector", "app=orders"}, {"logs", "--selector", "app=orders", "--all-containers", "--prefix", "--tail=200"}} {
			out, _ := exec.Command("kubectl", append([]string{"--namespace", "shop"}, args...)...).CombinedOutput()
			t.Logf("集群里的 orders：kubectl %s\n%s", args[0], out)
		}
	}()
	find := func(view model.ServiceListView, namespace, name string) *model.ServiceRow {
		rows := tracedServices(view)
		if i := slices.IndexFunc(rows, func(r model.ServiceRow) bool { return r.Namespace == namespace && r.Name == name }); i >= 0 {
			return &rows[i]
		}
		return nil
	}
	var view model.ServiceListView
	eventually(t, 5*time.Minute, func() error {
		view = model.ServiceListView{}
		if err := m.get("/api/v2/observe/services", &view); err != nil {
			return err
		}
		for _, name := range []string{"front", "orders"} {
			if r := find(view, outsideApp, name); r == nil || r.Outside == nil || !slices.Equal(r.Outside.Machines, []string{outside}) || r.Pods != nil || r.K8s != nil {
				return fmt.Errorf("外面的 %s：%s", name, asJSON(r))
			}
		}
		if r := find(view, "shop", "orders"); r == nil || r.Outside != nil || r.K8s == nil || r.ErrorPct != 0 {
			return fmt.Errorf("集群里的 orders：%s", asJSON(r))
		}
		return nil
	})
	if r := find(view, outsideApp, "front"); r.ErrorPct < 10 || r.ErrorPct > 25 || r.P99Ms < 600 {
		t.Errorf("front 的失败与变慢对不上发出去的：%s", asJSON(r))
	}

	var edges model.ServiceMapView
	from, middle, to := apm.ServiceNodeID(outsideApp, "front", ""), apm.ServiceNodeID(outsideApp, "orders", ""), apm.ServiceNodeID("shop", "orders", "")
	eventually(t, 3*time.Minute, func() error {
		edges = model.ServiceMapView{}
		if err := m.get("/api/v2/observe/services/map", &edges); err != nil {
			return err
		}
		for _, e := range [][2]string{{from, middle}, {middle, to}} {
			if !slices.ContainsFunc(edges.Edges, func(x model.ServiceMapEdge) bool { return x.Source == e[0] && x.Target == e[1] }) {
				return fmt.Errorf("依赖图上没有 %s → %s：%s", e[0], e[1], asJSON(edges.Edges))
			}
		}
		return nil
	})

	// 库里：集群里的那个一条不多，自称的一样都没有留下
	if got := m.count(t, "otel_traces", "ServiceName = 'orders' AND SpanKind = 'Server' AND ResourceAttributes['service.namespace'] != '"+outsideApp+"'"); got != sentOK {
		t.Errorf("集群里的 orders 收到 %d 个，要 %d 个", got, sentOK)
	}
	if got := m.count(t, "otel_traces", "startsWith(ResourceAttributes['service.namespace'], '_outside') AND (ResourceAttributes['k8s.pod.name'] != '' OR ResourceAttributes['k8s.node.name'] != '' OR ResourceAttributes['host.name'] != '"+outside+"')"); got != 0 {
		t.Errorf("%d 段还带着自称的 Pod、节点", got)
	}

	eventually(t, 3*time.Minute, func() error {
		var errors struct {
			Items []struct{ Service, Namespace string } `json:"items"`
		}
		if err := m.get("/api/v2/errors", &errors, "since", "1h"); err != nil {
			return err
		}
		if !slices.ContainsFunc(errors.Items, func(e struct{ Service, Namespace string }) bool {
			return e.Service == "front" && e.Namespace == outsideApp
		}) {
			return fmt.Errorf("错误里没有 front：%s", asJSON(errors.Items))
		}
		return nil
	})
	apps := m.detail(t).Apps
	if len(apps.Services) != 2 || len(apps.Drops) != 0 {
		t.Errorf("机器页上的应用 %s", asJSON(apps))
	}
	t.Logf("%s 用了 %s", agentUnit, memory(t, agentUnit))
	m.othersUntouched(t)
}

// count 库里一张表符合条件的几行
func (m *outsideMachine) count(t *testing.T, table, where string) int {
	t.Helper()
	pod := kubectl(t, "get", "pod", "--namespace", "atlhyper", "--selector", "app.kubernetes.io/component=station", "--output", "jsonpath={.items[0].metadata.name}")
	out := kubectl(t, "exec", "--namespace", "atlhyper", pod, "--container", "clickhouse", "--", "clickhouse-client", "--query", "SELECT count() FROM atlhyper."+table+" WHERE "+where)
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("%q：%v", out, err)
	}
	return n
}
