//go:build realcluster

package realcluster

import (
	"encoding/json"
	"fmt"
	"maps"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// 应用把数据先交给自己那台节点上的 Agent：认不认得出是哪个 Pod、别处来的进不进得来、Station 重启时丢不丢，
// 与直接送 Station 时写进库里的一不一样

// hosted 用节点网络的应用，听在 18081
const hosted = `
apiVersion: v1
kind: Namespace
metadata: { name: hosted }
---
apiVersion: apps/v1
kind: Deployment
metadata: { name: hosted, namespace: hosted, labels: { app: hosted } }
spec:
  selector: { matchLabels: { app: hosted } }
  template:
    metadata: { labels: { app: hosted } }
    spec:
      hostNetwork: true
      dnsPolicy: ClusterFirstWithHostNet
      containers:
        - name: hosted
          image: example.test/shop:ci
          imagePullPolicy: Never
          env:
            - { name: LISTEN, value: "127.0.0.1:18081" }
            - { name: OTEL_SERVICE_NAME, value: hosted }
            - { name: OTEL_EXPORTER_OTLP_ENDPOINT, value: "http://atlhyper-otel-collector.atlhyper:4317" }
`

func nodeIP(t *testing.T) string {
	t.Helper()
	return kubectl(t, "get", "node", "--output", `jsonpath={.items[0].status.addresses[?(@.type=="InternalIP")].address}`)
}

// placed 从 since 起，各服务的链路在库里的资源属性：「服务 Pod」→ 属性。同一个 Pod 送来的只该有一种
func placed(t *testing.T, since time.Time) (map[string]map[string]string, error) {
	t.Helper()
	out := kubectl(t, "exec", "--namespace", "atlhyper", stationPod(t), "--container", "clickhouse", "--", "clickhouse-client", "--database", "atlhyper", "--query",
		fmt.Sprintf("SELECT DISTINCT toJSONString(ResourceAttributes) FROM otel_traces WHERE Timestamp >= fromUnixTimestamp(%d) AND ServiceName IN ('web','api','relayed','hosted') FORMAT TSVRaw", since.Unix()))
	found := map[string]map[string]string{}
	for line := range strings.Lines(out) {
		var attributes map[string]string
		if err := json.Unmarshal([]byte(line), &attributes); err != nil {
			t.Fatalf("%q：%v", line, err)
		}
		key := attributes["service.name"] + " " + attributes["k8s.pod.name"]
		if before, ok := found[key]; ok && !maps.Equal(before, attributes) {
			return nil, fmt.Errorf("%s 有两种：%v 与 %v", key, before, attributes)
		}
		found[key] = attributes
	}
	if len(found) != 5 { // web 两个 Pod，别的各一个
		return nil, fmt.Errorf("有 %d 种，要 5 种：%v", len(found), found)
	}
	return found, nil
}

func sendForPlaces(t *testing.T, c *client) map[string]map[string]string {
	t.Helper()
	since := time.Now().Add(-time.Second)
	c.send(t, "http://web.shop.test", 60, 0, 0) // 它再去调 api
	c.send(t, "http://relayed.shop.test", 10, 0, 0)
	shell(t, "for i in 1 2 3 4 5; do curl --silent --show-error --fail --output /dev/null http://127.0.0.1:18081/; done")
	var got map[string]map[string]string
	eventually(t, 3*time.Minute, func() (err error) {
		got, err = placed(t, since)
		return err
	})
	return got
}

// viaAgent 应用的数据真的经过了 Agent；每个服务落在哪个 Pod，与 K8s 说的一样。返回库里写着的，留着与直接送的比
func viaAgent(t *testing.T, c *client) map[string]map[string]string {
	t.Helper()
	apply := exec.Command("kubectl", "apply", "--filename", "-")
	apply.Stdin = strings.NewReader(hosted)
	if out, err := apply.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	kubectl(t, "wait", "deployment", "--namespace", "hosted", "hosted", "--for=condition=Available", "--timeout=2m")
	if ports := kubectl(t, "get", "endpointslice", "--namespace", "atlhyper", "--selector", "kubernetes.io/service-name=atlhyper-otel-collector", "--output", "jsonpath={.items[*].ports[*].port}"); !strings.Contains(ports, "19317") {
		t.Fatalf("应用的 Service 后面是 %s，不是 Agent", ports)
	}
	got := sendForPlaces(t, c)
	if accepted := shell(t, `curl --silent --fail http://127.0.0.1:19888/metrics | grep '^otelcol_receiver_accepted_spans' || true`); !strings.Contains(accepted, "pod_intake") {
		t.Errorf("Agent 没有收到过应用的链路：%q", accepted)
	}

	var pods struct {
		Items []struct {
			Metadata struct{ Name, Namespace, UID string }
			Spec     struct{ NodeName string }
		}
	}
	if err := json.Unmarshal([]byte(kubectl(t, "get", "pod", "--namespace", "shop", "--output", "json")), &pods); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, p := range pods.Items {
		app := p.Metadata.Name[:strings.IndexByte(p.Metadata.Name, '-')]
		if app != "web" && app != "api" {
			continue
		}
		checked++
		attributes := got[app+" "+p.Metadata.Name]
		for key, want := range map[string]string{"k8s.pod.uid": p.Metadata.UID, "k8s.namespace.name": "shop", "k8s.deployment.name": app, "k8s.node.name": p.Spec.NodeName,
			"container.image.tag": "ci", "service.version": "ci", "k8s.pod.ip": ""} {
			if attributes[key] != want {
				t.Errorf("%s 的 %s 是 %q，要 %q", p.Metadata.Name, key, attributes[key], want)
			}
		}
	}
	if checked != 3 {
		t.Errorf("只核对了 %d 个 Pod", checked)
	}
	for _, nobody := range []string{"relayed ", "hosted "} { // 客户的采集器转来的、用节点网络的：说不出是哪个 Pod，不能乱写
		attributes, ok := got[nobody]
		if !ok || attributes["k8s.deployment.name"] != "" || attributes["k8s.daemonset.name"] != "" || attributes["k8s.pod.ip"] != "" {
			t.Errorf("%q 写成了 %v", nobody, attributes)
		}
	}
	for name, attributes := range got {
		for key := range attributes {
			if strings.HasPrefix(key, "_atl.") {
				t.Errorf("%s 留下了 %s", name, key)
			}
		}
	}
	return got
}

// refusesOutside 从这台节点以外连那两个口：刚连上就断开，一个字节都没有。
//
// 只有一台机器，外面的由另一个网络空间假扮：它接在一个网桥上，那个网桥同时接着一张（假的）网卡，与局域网接进来的样子一样
func refusesOutside(t *testing.T) {
	t.Cleanup(func() {
		_ = exec.Command("bash", "-c", "sudo ip netns delete lan; sudo ip link delete lan-bridge; sudo ip link delete lan-card").Run()
	})
	shell(t, `set -e
sudo ip netns add lan
sudo ip link add lan-card type dummy
sudo ip link add lan-bridge type bridge
sudo ip link add lan-here type veth peer name lan-there netns lan
sudo ip link set lan-card master lan-bridge
sudo ip link set lan-here master lan-bridge
for card in lan-card lan-here lan-bridge; do sudo ip link set $card up; done
sudo ip address add 198.18.7.1/24 dev lan-bridge
sudo ip netns exec lan ip link set lan-there up
sudo ip netns exec lan ip address add 198.18.7.2/24 dev lan-there
sudo ip netns exec lan ip route add default via 198.18.7.1`)
	address := nodeIP(t)
	const post = `curl --silent --max-time 10 --output /dev/null --write-out '%%{http_code} %%{num_connects} %%{exitcode}' --header 'Content-Type: application/json' --data '{}' http://%s:19318/v1/traces || true`
	if got := shell(t, fmt.Sprintf(post, address)); got != "200 1 0" { // 对照：同一条命令从节点自己来，收
		t.Errorf("从节点自己来的：%q", got)
	}
	// 连得上（说明网络是通的），没有回应：52 是对方什么都没说就断了，56 是断得更早
	if got := shell(t, "sudo ip netns exec lan "+fmt.Sprintf(post, address)); got != "000 1 52" && got != "000 1 56" {
		t.Errorf("从外面来的：%q", got)
	}
	if got := shell(t, fmt.Sprintf(`sudo ip netns exec lan timeout 10 bash -c 'exec 3<>/dev/tcp/%s/19317 && echo connected && timeout 5 cat <&3 | wc --bytes'`, address)); got != "connected\n0" {
		t.Errorf("从外面连 gRPC 的口：%q", got)
	}
	if said := kubectl(t, "logs", "--namespace", "atlhyper", "daemonset/atlhyper-agent", "--container", "agent"); !strings.Contains(said, "198.18.7.2") || !strings.Contains(said, "lan-card") {
		t.Error("Agent 的日志里没有写拒绝了谁、为什么")
	}
	agentOnlySees(t)
}

const whileRestarting = "/while-restarting"

// restartWhileSending Station 重启的时候应用照常送：恢复之后一条不少
func restartWhileSending(t *testing.T, c *client) {
	const count = 1800 // 三分钟：要比重启久
	type result struct {
		statuses map[string]int
		err      error
	}
	done := make(chan result, 1)
	start := time.Now()
	go func() {
		statuses, err := c.trySend("http://api.shop.test"+whileRestarting, count, 0, 0)
		done <- result{statuses, err}
	}()
	time.Sleep(10 * time.Second)
	stationRestart(t)
	restarted := time.Since(start)
	r := <-done
	if r.err != nil || r.statuses["200"] != count {
		t.Fatalf("请求 %v，%v", r.statuses, r.err)
	}
	if sending := time.Since(start); sending < restarted {
		t.Fatalf("发了 %s，重启到 %s 才好：没有盖住", sending, restarted)
	}
	where := fmt.Sprintf("FROM otel_traces WHERE ServiceName = 'api' AND SpanKind = 'Server' AND SpanAttributes['url.path'] = '%s/'", whileRestarting)
	eventually(t, 3*time.Minute, func() error {
		if got := askStore(t, "SELECT uniqExact(SpanId) "+where); got != count {
			return fmt.Errorf("到了 %d 条，发了 %d 条", got, count)
		}
		return nil
	})
	// 攒着的是 Station 一起来就涌进去的：那时它也要已经认得出各个 Pod
	unplaced := where + " AND ResourceAttributes['k8s.deployment.name'] != 'api'"
	if lost := askStore(t, "SELECT count() "+unplaced); lost > 0 {
		// 链路、指标、日志三路共用一个接收口，哪一路先准备好它就开了，别的两路认 Pod 的那一步还差零点几秒。对照采集器日志里
		// Starting HTTP server 与 k8s filtering、Everything is ready 的先后
		t.Errorf("%d 条说不出是哪个 Pod 的：\n%s采集器是 %s 起来的", lost,
			askStoreText(t, "SELECT count(), min(Timestamp), max(Timestamp), ResourceAttributes "+unplaced+" GROUP BY ResourceAttributes FORMAT Vertical"),
			kubectl(t, "get", "pod", "--namespace", "atlhyper", stationPod(t), "--output", `jsonpath={.status.containerStatuses[?(@.name=="collector")].state.running.startedAt}`))
	}
	t.Logf("重启用了 %s，前后发了 %d 条，库里 %d 行", (restarted - 10*time.Second).Round(time.Second), count, askStore(t, "SELECT count() "+where))
}

// sameWhenSentDirectly 照说明书改成直接送 Station：还是那几个 Pod，写进库里的与经过 Agent 的一个字不差
func sameWhenSentDirectly(t *testing.T, c *client, via map[string]map[string]string) {
	shell(t, "helm upgrade atlhyper ../../deploy/helm/atlhyper --namespace atlhyper --reset-then-reuse-values --set agent.applications.route=station --wait --timeout 5m")
	kubectl(t, "rollout", "status", "--namespace", "atlhyper", "daemonset/atlhyper-agent", "--timeout=3m")
	if listening := shell(t, "sudo ss --listening --tcp --numeric | grep --extended-regexp ':(19317|19318) ' || true"); listening != "" {
		t.Errorf("让应用直接送了，Agent 的口还开着：%s", listening)
	}
	direct := sendForPlaces(t, c)
	for key, want := range direct {
		if got := via[key]; !maps.Equal(got, want) {
			t.Errorf("%s：\n经过 Agent %v\n直接送     %v", key, got, want)
		}
	}
}
