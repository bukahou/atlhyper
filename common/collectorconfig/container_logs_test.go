package collectorconfig

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// logParams 收 shop 与 billing 两个命名空间的容器日志
func logParams() AgentParams {
	p := agentParams()
	p.Logs = LogParams{Namespaces: []string{"shop", "billing"}, PositionDir: "/var/lib/atlhyper-agent"}
	return p
}

// overlay 把样本里写着的盖到 base 上：表逐项合并，别的整个换掉
func overlay(base, added map[string]any) map[string]any {
	for key, value := range added {
		if table, ok := value.(map[string]any); ok {
			if under, ok := base[key].(map[string]any); ok {
				base[key] = overlay(under, table)
				continue
			}
		}
		base[key] = value
	}
	return base
}

// 开了容器日志：原来的一处不动，只多出 testdata/agent_logs.yaml 里写的
func TestRender_AgentWithLogsMatchesSample(t *testing.T) {
	added, err := os.ReadFile("testdata/agent_logs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range differences(renderTree(t, logParams()), overlay(agentSample(t), parseTree(t, added))) {
		t.Error(d)
	}
}

// 内存上限是按整个进程算的，两条管道共用一个的话，日志把内存顶上去时节点指标也被拒收，而抓取不会重试。
// 所以日志先停：它拒收时节点指标还有三分之一的余地；日志停在文件里等，不会少
func TestContainerLogs_StopBeforeNodeMetrics(t *testing.T) {
	c := logParams().layout()
	refusesAt := func(pipelineID string) int {
		limiter, ok := c.Processors[c.Service.Pipelines[pipelineID].Processors[0]].(memoryLimiter)
		if !ok {
			t.Fatalf("%s 要先过内存上限：%v", pipelineID, c.Service.Pipelines[pipelineID].Processors)
		}
		return limiter.LimitMiB - limiter.SpikeLimitMiB
	}
	if logs, metrics := refusesAt("logs"), refusesAt("metrics"); logs > metrics*2/3 || logs < metrics/2 {
		t.Errorf("日志到 %d MiB 停，节点指标到 %d MiB 停", logs, metrics)
	}
}

// logsOnlyParams 只收日志，没有 node-exporter 可抓
func logsOnlyParams() AgentParams {
	p := logParams()
	p.NodeExporter = NodeExporterParams{}
	return p
}

// 没有 node-exporter 可抓：只剩容器日志那一条管道，节点指标用的接收、处理、导出与管道一个都不留
func TestRender_AgentLogsOnly(t *testing.T) {
	added, err := os.ReadFile("testdata/agent_logs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := overlay(agentSample(t), parseTree(t, added))
	delete(at(t, want, "receivers"), "prometheus")
	processors := at(t, want, "processors")
	processors["memory_limiter/logs"] = processors["memory_limiter"] // 不用给别的让地方
	delete(processors, "memory_limiter")
	delete(at(t, want, "processors"), "resource/pod")
	delete(at(t, want, "exporters"), "otlp_http")
	delete(at(t, want, "service", "pipelines"), "metrics")
	for _, d := range differences(renderTree(t, logsOnlyParams()), want) {
		t.Error(d)
	}
}

// 没有点名命名空间：写了位置目录也一处都不多
func TestRender_AgentWithoutLogNamespaces(t *testing.T) {
	p := agentParams()
	p.Logs = LogParams{PositionDir: "/var/lib/atlhyper-agent"}
	got, err := Render(p)
	if err != nil {
		t.Fatal(err)
	}
	want, err := Render(agentParams())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("没有点名命名空间时多出了东西：\n%s", got)
	}
}

func fileLog(t *testing.T) fileLogReceiver {
	t.Helper()
	receiver, ok := logParams().layout().Receivers[receiverContainerLogs].(fileLogReceiver)
	if !ok {
		t.Fatal("没有读容器日志的接收器")
	}
	return receiver
}

// 只打开点名的命名空间的文件；运行时换下来的那一个也读，压缩过的与压到一半的不读
func TestContainerLogs_FilesRead(t *testing.T) {
	const uid = "00000000-0000-0000-0000-000000000002"
	for path, want := range map[string]bool{
		"/var/log/pods/shop_checkout-7d4b9_" + uid + "/app/0.log":                        true,
		"/var/log/pods/billing_ledger-0_" + uid + "/app/12.log":                          true,
		"/var/log/pods/shop_checkout-7d4b9_" + uid + "/app/0.log.20261226-203000":        true,
		"/var/log/pods/shop_checkout-7d4b9_" + uid + "/app/0.log.20261226-203000.gz":     false,
		"/var/log/pods/shop_checkout-7d4b9_" + uid + "/app/0.log.20261226-203000.tmp":    false,
		"/var/log/pods/shop-admin_console-0_" + uid + "/app/0.log":                       false, // 名字只是开头一样
		"/var/log/pods/workshop_shop-0_" + uid + "/app/0.log":                            false,
		"/var/log/pods/observability_atlhyper-agent-x7k2p_" + uid + "/collector/0.log":   false,
		"/var/log/pods/observability_shop_" + uid + "/shop_/0.log":                       false, // Pod 与容器叫这个名字
		"/var/log/pods/billing_ledger-0_" + uid + "/app/0.log.20261226-203000.gz.backup": false,
	} {
		var got bool
		for _, pattern := range fileLog(t).Include {
			matched, err := filepath.Match(pattern, path)
			if err != nil {
				t.Fatal(err)
			}
			got = got || matched
		}
		if got != want {
			t.Errorf("%s 读 = %v，要 %v", path, got, want)
		}
	}
}

// 换下来的文件名官方的 container 解析也要认：它从路径里取命名空间、Pod、容器，认不出时整行丢掉。
// 写法抄自 pkg/stanza/operator/parser/container/parser.go（contrib v0.151.0）的 logpathPattern
func TestContainerLogs_PathsAreUnderstood(t *testing.T) {
	path := regexp.MustCompile(`^.*(\/|\\)(?P<namespace>[^_]+)_(?P<pod_name>[^_]+)_(?P<uid>[a-f0-9\-]+)(\/|\\)(?P<container_name>[^\._]+)(\/|\\)(?P<restart_count>\d+)\.log(\.\d{8}-\d{6})?$`)
	for _, name := range []string{"0.log", "3.log.20261226-203000"} {
		file := "/var/log/pods/shop_checkout-7d4b9_00000000-0000-0000-0000-000000000002/app/" + name
		m := path.FindStringSubmatch(file)
		if m == nil {
			t.Errorf("认不出 %s", file)
			continue
		}
		if ns, pod, container := m[path.SubexpIndex("namespace")], m[path.SubexpIndex("pod_name")], m[path.SubexpIndex("container_name")]; ns != "shop" || pod != "checkout-7d4b9" || container != "app" {
			t.Errorf("%s 认成了 %s / %s / %s", file, ns, pod, container)
		}
	}
}

// 送不出去时停在文件里等，不攒在内存里：导出不带队列、一直重试；接收器遇到拒收也一直重试
func TestContainerLogs_WaitInTheFile(t *testing.T) {
	c := logParams().layout()
	exporter := c.Exporters[exporterStationLogs].(otlpHTTPExporter)
	if exporter.Queue != (noQueue{}) {
		t.Errorf("容器日志的导出带了队列：%+v", exporter.Queue)
	}
	for who, retry := range map[string]retryPolicy{"导出": exporter.Retry, "接收": fileLog(t).Retry} {
		if !retry.Enabled || retry.MaxElapsedTime != "0s" {
			t.Errorf("%s 那一头会放弃：%+v", who, retry)
		}
	}
	if pipeline := c.Service.Pipelines["logs"]; len(pipeline.Exporters) != 1 || pipeline.Exporters[0] != exporterStationLogs {
		t.Errorf("容器日志从 %v 送出去", pipeline.Exporters)
	}
	if pipeline := c.Service.Pipelines["metrics"]; len(pipeline.Exporters) != 1 || pipeline.Exporters[0] != exporterStation {
		t.Errorf("节点指标从 %v 送出去", pipeline.Exporters)
	}
	for id := range c.Processors {
		if strings.HasPrefix(id, "batch") {
			t.Errorf("%s 会先收下再送，停不住读文件的那一头", id)
		}
	}
}

// 一批再大也不超过 Station 肯收的一次请求：超过的会被当成「不用重试」丢掉。
//
// 批里最多几条，照 contrib v0.151.0 的源码数：读文件一次最多 100 行（fileconsumer/internal/reader/factory.go）；
// 解析之后与送出之前各有一处攒批，攒着的不到 100 条时并上新来的（operator/helper/emitter.go）。
// 一条最长：拼到超过上限才断开，断开时已经多拼了一段，containerd 一段最多 16 KiB。
// Station 的 OTLP/HTTP 一次最多收 20 MiB（confighttp 的默认值，生成的配置没有改它）
func TestContainerLogs_LargestRequestIsAccepted(t *testing.T) {
	const (
		read, held   = 100, 99
		chunk        = 16 << 10
		perRecord    = 512 // 属性与编码
		stationLimit = 20 << 20
	)
	longest := fileLog(t).Operators[0].MaxLogSize + chunk
	if biggest := (read + held + held) * (longest + perRecord); biggest > stationLimit {
		t.Errorf("最大的一批 %d 字节，Station 一次最多收 %d", biggest, stationLimit)
	}
}

// 第一次打开时最多往回收几天：导入一批跨太多天的数据，ClickHouse 会因为分区太多整批拒绝（默认一次最多 100 个分区，表按天分区）
func TestContainerLogs_OldLinesAreLeftOut(t *testing.T) {
	filter := logParams().layout().Processors[processorOldLogs].(logFilter)
	m := regexp.MustCompile(`^log\.time < Now\(\) - Duration\("(\d+)h"\)$`).FindStringSubmatch(strings.Join(filter.Conditions, "\n"))
	if m == nil {
		t.Fatalf("丢掉旧日志的条件变了，这里要跟着改：%q", filter.Conditions)
	}
	if hours, _ := strconv.Atoi(m[1]); hours < 24 || hours/24 >= 90 {
		t.Errorf("往回收 %d 小时", hours)
	}
}

func TestAgentParams_ValidateLogs(t *testing.T) {
	for _, tc := range []struct {
		name string
		logs LogParams
		want []string // 报错里要有的
	}{
		{"一个", LogParams{[]string{"shop"}, "/data"}, nil},
		{"不收", LogParams{}, nil},
		{"名字不合规则", LogParams{[]string{"shop", "Shop_1"}, "/data"}, []string{`"Shop_1"`}},
		{"通配符", LogParams{[]string{"*"}, "/data"}, []string{`"*"`}},
		{"空的一项", LogParams{[]string{"shop", ""}, "/data"}, []string{`""`}},
		{"写了两次", LogParams{[]string{"shop", "billing", "shop"}, "/data"}, []string{`"shop"`, "两次"}},
		{"自己所在的", LogParams{[]string{"shop", "observability"}, "/data"}, []string{`"observability"`, "绕圈"}},
		{"没有位置目录", LogParams{[]string{"shop"}, ""}, []string{"目录"}},
		{"位置目录不是绝对路径", LogParams{[]string{"shop"}, "positions"}, []string{"目录", `"positions"`}},
		{"几处一起说", LogParams{[]string{"A", "observability"}, ""}, []string{`"A"`, `"observability"`, "目录"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := agentParams()
			p.Logs = tc.logs
			_, err := Render(p)
			if (err != nil) != (len(tc.want) > 0) {
				t.Fatalf("err = %v", err)
			}
			for _, part := range tc.want {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("报错里没有 %q：%v", part, err)
				}
			}
		})
	}
}
