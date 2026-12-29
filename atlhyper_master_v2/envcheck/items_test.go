package envcheck

import (
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// about 结果里说这几样的那几行
func about(f Facts, keys ...string) string {
	var out []string
	for _, line := range strings.Split(lines(Judge(f)), "\n") {
		if parts := strings.Fields(line); len(parts) > 1 && slices.Contains(keys, parts[1]) {
			out = append(out, strings.TrimSpace(line))
		}
	}
	return strings.Join(out, "\n")
}

type itemCase struct {
	name string
	base func() Facts
	with func(f Facts) Facts
	want string
}

func runItems(t *testing.T, keys []string, cases []itemCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.with(tc.base())
			if got, want := about(f, keys...), strings.TrimSpace(strings.ReplaceAll(tc.want, "\t", "")); got != want {
				t.Errorf("得出\n%s\n应为\n%s", got, want)
			}
		})
	}
}

func plain() Facts { return installed("v1.32.0") }

func change(edit func(s *cluster.ClusterSnapshot)) func(f Facts) Facts {
	return func(f Facts) Facts { edit(f.Snapshot); return f }
}

func signal(f Facts, name string, status model.FreshnessStatus, at string) Facts {
	for i := range f.Freshness.Signals {
		if f.Freshness.Signals[i].Signal == name {
			f.Freshness.Signals[i].Status, f.Freshness.Signals[i].LastDataAt = status, at
		}
	}
	return f
}

const missingIngress = " 缺了 ingress.missing"

func TestIngress(t *testing.T) {
	gateway := []cluster.EnvironmentClass{{Name: "cilium", Controller: "io.cilium/gateway-controller"}}
	runItems(t, []string{model.EnvironmentIngress, model.EnvironmentIngressOther, model.EnvironmentIngressRetired}, []itemCase{
		{"Cilium 没有开", plain, change(func(s *cluster.ClusterSnapshot) { s.Environment.GatewayClasses = gateway }),
			"要做 ingress_requests [state.missing] ingress.off → command " + upgrade + "station.collector.scrape.ciliumEnvoy=true" + missingIngress},
		{"不知道开没开：照没有开说", plain, change(func(s *cluster.ClusterSnapshot) { s.Environment.GatewayClasses, s.Environment.Scrapes = gateway, nil }),
			"要做 ingress_requests [state.missing] ingress.off → command " + upgrade + "station.collector.scrape.ciliumEnvoy=true" + missingIngress},
		{"开着，没有抓到", plain, change(func(s *cluster.ClusterSnapshot) {
			s.Environment.GatewayClasses, s.Environment.Scrapes = gateway, &cluster.CollectorScrapes{CiliumEnvoy: true}
		}), "留意 ingress_requests [state.missing] ingress.nothing → link  troubleshooting" + missingIngress},
		{"由 Argo CD 照清单装的：给那一项怎么写，不给会被改回去的命令", plain, change(func(s *cluster.ClusterSnapshot) {
			s.Environment.GatewayClasses = gateway
			s.ArgoApps = []cluster.ArgoApp{{Name: "atlhyper"}}
		}), "要做 ingress_requests [state.missing] ingress.off → setting station.collector.scrape.ciliumEnvoy=true" + missingIngress},
		{"不是用安装包装的", plain, change(func(s *cluster.ClusterSnapshot) { s.Environment.GatewayClasses, s.StatefulSets = gateway, nil }),
			"要做 ingress_requests [state.missing] ingress.off → setting station.collector.scrape.ciliumEnvoy=true" + missingIngress},
		{"Cilium 自己的 Ingress：只认 Gateway", plain, change(func(s *cluster.ClusterSnapshot) {
			s.Environment.IngressClasses = []cluster.EnvironmentClass{{Name: "cilium", Controller: "cilium.io/ingress-controller"}}
		}), "留意 ingress_requests [state.not_yet] ingress.cilium_class" + missingIngress},
		{"认不出是哪一种：照它写的给，不猜", plain, change(func(s *cluster.ClusterSnapshot) {
			s.Environment.IngressClasses = []cluster.EnvironmentClass{{Name: "nginx", Controller: "example.com/edge"}}
		}), `留意 ingress_requests [state.not_yet] ingress.unknown_kind{"controllers":["example.com/edge"]}` + missingIngress},
		{"k3s 自带的 Traefik 还在，路由写的是 nginx：两种都算", plain, change(func(s *cluster.ClusterSnapshot) {
			s.Environment.IngressClasses = []cluster.EnvironmentClass{{Name: "traefik", Controller: "traefik.io/ingress-controller", Default: true}, {Name: "nginx", Controller: "k8s.io/ingress-nginx"}}
			s.Ingresses = []cluster.Ingress{{Summary: cluster.IngressSummary{IngressClass: "nginx"}}}
		}), `留意 ingress_requests [state.not_yet] ingress.not_yet{"kinds":["Traefik","ingress-nginx"]}` + missingIngress + "\n留意 ingress_nginx_retired [state.harmless] retired.why"},
		{"一种认得出、一种认不出", plain, change(func(s *cluster.ClusterSnapshot) {
			s.Environment.IngressClasses = []cluster.EnvironmentClass{{Name: "a", Controller: "traefik.io/ingress-controller"}, {Name: "b", Controller: "example.com/edge"}}
		}), `留意 ingress_requests [state.not_yet] ingress.mixed{"controllers":["example.com/edge"],"kinds":["Traefik"]}` + missingIngress},
		{"Cilium 到了，另有一种采不到的", ciliumAllOn, change(func(s *cluster.ClusterSnapshot) {
			s.Environment.IngressClasses = []cluster.EnvironmentClass{{Name: "nginx", Controller: "k8s.io/ingress-nginx", Default: true}}
		}), `留意 ingress_requests_other [state.not_yet] ingress.not_yet{"kinds":["ingress-nginx"]}` + missingIngress + "\n留意 ingress_nginx_retired [state.harmless] retired.why\n" +
			`正常 ingress_requests ingress.ok{"backends":2,"kinds":["Cilium"]}`},
		{"装着的类没有用到：说用到的那一种", plain, change(func(s *cluster.ClusterSnapshot) {
			s.Environment.GatewayClasses = append(slices.Clone(gateway), cluster.EnvironmentClass{Name: "istio", Controller: "istio.io/gateway-controller"}, cluster.EnvironmentClass{Name: "istio-waypoint", Controller: "istio.io/mesh-controller"})
			s.Gateways = []cluster.Gateway{{ClassName: "istio"}}
		}), `留意 ingress_requests [state.not_yet] ingress.not_yet{"kinds":["Istio"]}` + missingIngress},
		{"没有读到有哪几种", plain, change(func(s *cluster.ClusterSnapshot) { s.Environment.Unread = []string{cluster.EnvironmentIngressClasses} }),
			"不知道 ingress_requests ingress.unread"},
		{"旧版 Station 不带", plain, change(func(s *cluster.ClusterSnapshot) { s.Environment = nil }), "不知道 ingress_requests station.old"},
		{"数据到了，认不出从哪来", ciliumAllOn, change(func(s *cluster.ClusterSnapshot) { s.Environment.GatewayClasses = nil }),
			`正常 ingress_requests ingress.ok_plain{"backends":2}`},
	})
}

func TestLogs(t *testing.T) {
	received := func(set []string, sources ...cluster.LogSource) func(Facts) Facts {
		return change(func(s *cluster.ClusterSnapshot) {
			s.Environment.ContainerLogs = &cluster.ContainerLogSources{Namespaces: set, Received: sources}
		})
	}
	empty := []cluster.LogSource{}
	runItems(t, []string{model.EnvironmentLogs, model.EnvironmentLogsTwice}, []itemCase{
		{"写错了命名空间", plain, received([]string{"shpo"}, empty...), `留意 logs [state.look] logs.no_such{"namespaces":["shpo"]} → link  container_logs`},
		{"写对了，最近没有收到", plain, func(f Facts) Facts {
			f = received([]string{"shop"})(f)
			f.Snapshot.Environment.ContainerLogs.Received = empty
			return f
		}, `留意 logs [state.missing] logs.quiet{"namespaces":["shop"]} → link  container_logs 缺了 logs.missing`},
		{"一个写错了，别的也没收到：先说写错的", plain, func(f Facts) Facts {
			f = received([]string{"shop", "shpo"})(f)
			f.Snapshot.Environment.ContainerLogs.Received = empty
			return f
		}, `留意 logs [state.look] logs.no_such{"namespaces":["shpo"]} → link  container_logs`},
		{"有的到了，另一个写错了", plain, received([]string{"shop", "shpo"}, cluster.LogSource{Namespace: "shop", Workload: "Deployment/web", Container: 40}),
			`留意 logs [state.look] logs.no_such{"namespaces":["shpo"]} → link  container_logs` + "\n" + `正常 logs logs.containers{"namespaces":["shop"]}`},
		{"应用自己发，容器的没有收：不算缺", plain, received([]string{}, cluster.LogSource{Namespace: "shop", Workload: "Deployment/web", App: 40}),
			`正常 logs logs.apps{"count":1}`},
		{"应用自己发，最近没有新的", plain, func(f Facts) Facts { return signal(f, "logs", model.FreshnessIdle, ago(time.Hour)) },
			`正常 logs logs.idle{"at":"` + ago(time.Hour) + `"}`},
		{"同一个工作负载收了两遍", plain, received([]string{"shop"}, cluster.LogSource{Namespace: "shop", Workload: "Deployment/web", App: 400, Container: 390}),
			`留意 logs_twice [state.twice] logs.twice{"count":1,"workloads":["shop/Deployment/web"]} → link  container_logs` + "\n" +
				`正常 logs logs.both{"count":1,"namespaces":["shop"]}`},
		{"没有告诉 Station 收哪些", plain, change(func(s *cluster.ClusterSnapshot) { s.Environment.ContainerLogs = nil }), "不知道 logs logs.unread"},
		{"还没有查到", plain, change(func(s *cluster.ClusterSnapshot) { s.Environment.ContainerLogs.Received = nil }), "不知道 logs logs.unread"},
		{"旧版 Station", plain, change(func(s *cluster.ClusterSnapshot) { s.Environment = nil }), "不知道 logs station.old"},
	})
}

func TestTraces(t *testing.T) {
	keys := []string{model.EnvironmentTraces, model.EnvironmentSampled, model.EnvironmentSampledRaw, model.EnvironmentNoPodInfo}
	runItems(t, keys, []itemCase{
		{"见过、现在没有请求", plain, change(func(s *cluster.ClusterSnapshot) {
			s.OTel.KnownServiceEnvs = []apm.KnownServiceEnv{{Namespace: "shop", Name: "web"}, {Namespace: "shop", Name: "web", Environment: "dev"}}
		}), `正常 traces traces.quiet{"count":1}`},
		{"没有说是哪个 Pod 发的", plain, change(func(s *cluster.ClusterSnapshot) {
			s.OTel.APMServices = []apm.APMService{{Name: "web", Namespace: "shop"}, service("checkout")}
		}), `留意 no_pod_info [state.look] no_pod_info.why{"count":1,"services":["web"]} → link  connect_apps` + "\n" + `正常 traces traces.ok{"count":2}`},
		{"只送来一部分、比例认不出", plain, change(func(s *cluster.ClusterSnapshot) {
			s.OTel.APMServices = []apm.APMService{service("web")}
			s.OTel.Conformance = &apm.ConformanceReport{Services: []apm.ServiceConformance{{Namespace: "shop", Name: "web", Metered: &apm.MeteredRequests{Requests: 1000, Spans: 200}}}}
		}), `留意 sampled_raw [state.sampled{"percent":20}] sampled.raw{"count":1,"services":["web"]} → link  connect_apps` + "\n" + `正常 traces traces.ok{"count":1}`},
	})
}

func TestUsage(t *testing.T) {
	keys := []string{model.EnvironmentNodeMetrics, model.EnvironmentContainerUsage, model.EnvironmentVolumes, model.EnvironmentTemperature,
		model.EnvironmentWindowsNodes, model.EnvironmentVirtualNodes, model.EnvironmentStation}
	runItems(t, keys, []itemCase{
		{"有一台没有送来", ciliumAllOn, change(func(s *cluster.ClusterSnapshot) { s.OTel.MetricsNodes = s.OTel.MetricsNodes[:1] }),
			`留意 node_metrics [state.partly{"got":1,"total":2}] nodes.partly{"count":1,"nodes":["node-2"]} → link  troubleshooting 缺了 nodes.missing
			正常 container_usage usage.ok{"got":1,"total":1}
			正常 volumes volumes.ok{"count":1}
			正常 station station.alone`},
		{"一台都没有送来", ciliumAllOn, func(f Facts) Facts {
			f.Snapshot.OTel.MetricsNodes, f.Snapshot.OTel.NodeMetricsOverdue = nil, true
			return signal(f, "metrics", model.FreshnessAbsent, "")
		}, `留意 node_metrics [state.missing] nodes.none → link  troubleshooting 缺了 nodes.missing
			正常 container_usage usage.ok{"got":1,"total":1}
			正常 volumes volumes.ok{"count":1}
			正常 station station.alone`},
		{"Windows 与按 Pod 计费的不算在内", ciliumAllOn, change(func(s *cluster.ClusterSnapshot) {
			win, virtual := node("win-1", "v1.32.0"), node("fargate-1", "v1.32.0")
			win.Info.OperatingSystem, virtual.Labels = "windows", map[string]string{"eks.amazonaws.com/compute-type": "fargate"}
			s.Nodes = append(s.Nodes, win, virtual)
		}), `正常 node_metrics nodes.ok{"got":2,"total":2}
			正常 container_usage usage.ok{"got":1,"total":1}
			正常 volumes volumes.ok{"count":1}
			正常 station station.ok
			没有 windows_nodes windows.why{"count":1,"nodes":["win-1"]}
			没有 virtual_nodes virtual.why{"count":1,"nodes":["fargate-1"]}`},
		{"装着 metrics-server、没有给出数；有一台没有温度", ciliumAllOn, change(func(s *cluster.ClusterSnapshot) {
			s.Pods[0].Status.CPUUsage = ""
			s.OTel.MetricsNodes[1].Temperature = metrics.NodeTemperature{}
		}), `留意 container_usage [state.missing] usage.empty → link  metrics_server 缺了 usage.missing
			正常 node_metrics nodes.ok{"got":2,"total":2}
			正常 volumes volumes.ok{"count":1}
			正常 station station.ok
			没有 temperature temperature.some{"count":1,"nodes":["node-2"]}`},
		{"接口组没有读到：说不出装没装", ciliumAllOn, change(func(s *cluster.ClusterSnapshot) {
			s.Pods[0].Status.CPUUsage, s.Environment.Unread = "", []string{cluster.EnvironmentAPIGroups}
			s.OTel.MetricsNodes[1].Temperature, s.OTel.MetricsNodes[1].Unavailable = metrics.NodeTemperature{}, []string{metrics.SectionTemperature}
		}), `正常 node_metrics nodes.ok{"got":2,"total":2}
			正常 volumes volumes.ok{"count":1}
			正常 station station.ok
			不知道 container_usage usage.unread`},
	})
}

func TestStore(t *testing.T) {
	usage := func(u *cluster.StoreUsage, reason string) func(Facts) Facts {
		return func(f Facts) Facts {
			f.Snapshot.Environment.Store, f.Freshness.EarliestReason = u, reason
			week := int64(7 * 24 * 3600)
			f.Snapshot.OTel.Freshness.EarliestRetentionSeconds = &week
			return f
		}
	}
	runItems(t, []string{model.EnvironmentStore}, []itemCase{
		{"没有查到", plain, usage(nil, model.EarliestStarted), "不知道 store store.unread"},
		{"还没写满一天", plain, usage(&cluster.StoreUsage{UsedBytes: 5, FreeBytes: 100}, model.EarliestStarted), `正常 store store.new{"used":5}`},
		{"已经在删旧的：剩得再少也不会满", plain, usage(&cluster.StoreUsage{UsedBytes: 700, FreeBytes: 100, DayBytes: 100}, model.EarliestExpired), `正常 store store.steady{"used":700}`},
		{"等不到删旧的就满了", plain, usage(&cluster.StoreUsage{UsedBytes: 100, FreeBytes: 500, DayBytes: 100}, model.EarliestStarted),
			`留意 store [state.full{"days":5}] store.full{"days":5,"free":500,"keep":7,"used":100} → link  troubleshooting`},
		{"已经存了几天的，只要等剩下的那几天", plain, func(f Facts) Facts {
			f = usage(&cluster.StoreUsage{UsedBytes: 300, FreeBytes: 500, DayBytes: 100}, model.EarliestStarted)(f)
			f.Snapshot.OTel.Freshness.EarliestAt = now.Add(-73 * time.Hour)
			return f
		}, `正常 store store.ok{"days":5,"used":300}`},
		{"刚好等得到", plain, usage(&cluster.StoreUsage{UsedBytes: 100, FreeBytes: 700, DayBytes: 100}, model.EarliestStarted), `正常 store store.ok{"days":7,"used":100}`},
	})
}

func TestProbesAndDrops(t *testing.T) {
	keys := []string{model.EnvironmentProbes, model.EnvironmentInsideBlocked, model.EnvironmentDrops}
	runItems(t, keys, []itemCase{
		{"没有问到：不当成没有域名", ciliumAllOn, func(f Facts) Facts { f.Hosts, f.HostsKnown = nil, false; return f },
			"正常 packet_drops drops.ok\n不知道 probes probes.unread"},
		{"没有域名：不用问", plain, func(f Facts) Facts { f.HostsKnown = false; return f }, "没有 probes probes.none\n没有 packet_drops drops.unknown"},
		{"有域名，还没有结果", ciliumAllOn, func(f Facts) Facts { f.Hosts = nil; return f }, "正常 packet_drops drops.ok\n不知道 probes probes.unread"},
		{"结果没有地方发", ciliumAllOn, change(func(s *cluster.ClusterSnapshot) { s.ProbeExport = cluster.ProbeExportNone }),
			"留意 probes [state.off] probes.no_export → link  troubleshooting\n正常 packet_drops drops.ok"},
		{"Cilium，丢包没有开", ciliumAllOn, change(func(s *cluster.ClusterSnapshot) { s.OTel.PacketDrops, s.Environment.Scrapes.CiliumDrops = nil, false }),
			"留意 packet_drops [state.off] drops.off → command " + upgrade + "station.collector.scrape.ciliumDrops=true 缺了 drops.missing\n" + `正常 probes probes.ok{"count":1}`},
		{"Cilium，开着没有抓到", ciliumAllOn, change(func(s *cluster.ClusterSnapshot) { s.OTel.PacketDrops = &metrics.PacketDrops{} }),
			"留意 packet_drops [state.missing] drops.nothing 缺了 drops.missing\n" + `正常 probes probes.ok{"count":1}`},
		{"接口组没有读到：说不出网络插件", ciliumAllOn, change(func(s *cluster.ClusterSnapshot) {
			s.OTel.PacketDrops, s.Environment.Unread = nil, []string{cluster.EnvironmentAPIGroups}
		}), `正常 probes probes.ok{"count":1}` + "\n不知道 packet_drops drops.unread"},
	})
}

func TestMeshAndUnreadKinds(t *testing.T) {
	istio := func(running bool) func(Facts) Facts {
		return change(func(s *cluster.ClusterSnapshot) {
			s.Environment.APIGroups = append(s.Environment.APIGroups, "networking.istio.io")
			if running {
				s.Pods = append(s.Pods, cluster.Pod{Labels: map[string]string{"app": "istiod"}})
			}
		})
	}
	runItems(t, []string{model.EnvironmentMesh, model.EnvironmentK8s}, []itemCase{
		{"Istio", plain, istio(true), "正常 k8s k8s.ok{\"seconds\":12}\n" + `没有 mesh mesh.why{"kinds":["Istio"]}`},
		{"卸载了、接口还留着：不算装着", plain, istio(false), `正常 k8s k8s.ok{"seconds":12}`},
		{"只有网格的通用接口：认不出是哪一家", plain, change(func(s *cluster.ClusterSnapshot) {
			s.Environment.APIGroups = append(s.Environment.APIGroups, "split.smi-spec.io")
		}),
			"正常 k8s k8s.ok{\"seconds\":12}\n没有 mesh mesh.unknown"},
		{"有几类没有读到；一时沿用旧数据的不说", plain, change(func(s *cluster.ClusterSnapshot) {
			s.StaleKinds = []cluster.StaleKind{{Kind: "secrets", Unavailable: true}, {Kind: "pods"}}
		}), `留意 k8s [state.unreadable] k8s.unread{"kinds":["secrets"]} → link  troubleshooting` + "\n" + `正常 k8s k8s.ok{"seconds":12}`},
	})
}

// 收数据的那一层自己不好时：各样没有收到说明不了什么，⛔ 不让人去开它们
func TestTelemetryLayer(t *testing.T) {
	runItems(t, []string{model.EnvironmentTelemetry, model.EnvironmentIngress, model.EnvironmentLogs, model.EnvironmentTraces, model.EnvironmentNodeMetrics, model.EnvironmentStore}, []itemCase{
		{"没有装", k3sNginx, change(func(s *cluster.ClusterSnapshot) { s.Telemetry, s.OTel = cluster.TelemetryNone, nil }),
			"留意 telemetry [state.off] telemetry.none → link  upgrade"},
		{"断了", k3sNginx, func(f Facts) Facts { return signal(f, "metrics", model.FreshnessStale, ago(time.Hour)) },
			`留意 telemetry [state.stopped] telemetry.down{"at":"` + ago(time.Hour) + `"} → link  troubleshooting
			不知道 ingress_requests telemetry.after
			不知道 logs telemetry.after
			不知道 traces telemetry.after
			不知道 node_metrics telemetry.after`},
		{"存数据的库查不了", plain, func(f Facts) Facts { return signal(f, "metrics", model.FreshnessStale, "") },
			`留意 telemetry [state.stopped] telemetry.unavailable → link  troubleshooting
			不知道 ingress_requests telemetry.after
			不知道 logs telemetry.after
			不知道 traces telemetry.after
			不知道 node_metrics telemetry.after`},
		{"刚装好", k3sNginx, func(f Facts) Facts {
			f.Snapshot.OTel.MetricsNodes = nil
			return signal(f, "metrics", model.FreshnessAbsent, "")
		}, `不知道 ingress_requests starting
			不知道 logs starting
			不知道 traces starting
			不知道 node_metrics starting`},
	})
	starting := signal(k3sNginx(), "metrics", model.FreshnessAbsent, "")
	starting.Snapshot.OTel.MetricsNodes = nil
	if got := Judge(starting).Summary.Code; got != model.EnvSummaryUnknown {
		t.Errorf("刚装好时最上面那一句：%s", got)
	}
}

// 断了连接：说的是断之前的样子，照旧分得出四类
func TestOffline(t *testing.T) {
	f := signal(k3sNginx(), "metrics", model.FreshnessStale, ago(time.Hour))
	f.Online, f.HostsKnown, f.Hosts = false, false, nil
	got := Judge(f)
	if got.Summary.Code != model.EnvSummaryOffline || got.Summary.Params["at"] != ago(12*time.Second) || len(got.Todo) != 2 {
		t.Errorf("%s", lines(got))
	}
	if about(f, model.EnvironmentK8s, model.EnvironmentStation) != "" {
		t.Errorf("断了还说在跑：%s", lines(got))
	}
}

// 说的每一句、每一样都在登记的表里（页面照表出句子与名字）
func TestJudge_OnlyListedCodes(t *testing.T) {
	codes, keys := model.EnvironmentCodes(), model.EnvironmentKeys()
	for _, c := range []model.EnvironmentCheck{Judge(k3sNginx()), Judge(ciliumAllOn()), Judge(Facts{})} {
		phrases, named := append([]model.Phrase{c.Summary}, c.Tags...), []string{}
		for _, it := range slices.Concat(c.Todo, c.Attention) {
			phrases, named = append(phrases, it.Tag, it.Why), append(named, it.Key)
			if it.Missing != nil {
				phrases = append(phrases, *it.Missing)
			}
		}
		for _, r := range slices.Concat(c.Fine, c.Absent, c.Unknown) {
			phrases, named = append(phrases, r.Text), append(named, r.Key)
		}
		for _, p := range phrases {
			if !slices.Contains(codes, p.Code) {
				t.Errorf("%s 没有登记", p.Code)
			}
		}
		for _, k := range named {
			if !slices.Contains(keys, k) {
				t.Errorf("%s 没有登记", k)
			}
		}
	}
}
