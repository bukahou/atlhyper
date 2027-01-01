package collectorconfig

import (
	"strings"
	"time"

	"AtlHyper/common/metricnames"
)

// 每台机器上的采集器抓本机的 kubelet，推给 Station。抓什么、留什么与 Station 自己去抓时是同一份（kubeletStats、kubeletVolumesJob），
// 另外多一样容器被限流的（kubeletThrottlingJob）。
//
// 用采集器自己的账号，只要 nodes/stats 与 nodes/metrics 的读权限；连的是这台机器自己的地址。
// ⛔ 不用 auth_type: kubeConfig：那是经 API Server 转，要 nodes/proxy，等于能进任何 Pod。

// 推给 Station 的数据里写明来自 kubelet，见 keepKubeletAsIs；这个属性不入库
const (
	sourceAttribute = "atlhyper.source"
	sourceKubelet   = "kubelet"
)

// kubeletScrapes 这么长的时间里一共抓几次
func kubeletScrapes(d time.Duration) (total int) {
	for _, interval := range []time.Duration{kubeletUsageInterval, kubeletVolumesInterval, kubeletThrottlingInterval} {
		total += scrapesWithin(d, interval)
	}
	return total
}

func addOwnKubelet(c *config, p AgentParams) {
	c.Receivers[receiverOwnKubelet] = kubeletStats(literal(p.Kubelet.Address))
	c.Processors[processorKubelet] = keepKubeletUsage()

	own := []staticTarget{{Targets: []string{literal(p.Kubelet.Address)}}}
	volumes, throttling := kubeletVolumesJob(), kubeletThrottlingJob()
	volumes.Static, throttling.Static = own, own
	c.Receivers[receiverKubeletVolumes], c.Receivers[receiverKubeletThrottling] = scrape(volumes), scrape(throttling)

	// 机器名：Station 去抓时由发现到的节点给
	c.Processors[processorFromKubelet] = resourceProcessor{Attributes: []attributeAction{
		insertAttribute("k8s.node.name", p.NodeName),
		insertAttribute(sourceAttribute, sourceKubelet),
	}}
	pushed := func(receiver string, processors ...string) pipeline {
		return pipeline{
			Receivers:  []string{receiver},
			Processors: append(append([]string{processorMemory}, processors...), processorFromKubelet),
			Exporters:  []string{exporterStation},
		}
	}
	c.Service.Pipelines["metrics/kubeletstats"] = pushed(receiverOwnKubelet, processorKubelet)
	c.Service.Pipelines["metrics/kubelet_volumes"] = pushed(receiverKubeletVolumes, addVolumeProcessors(c)...)
	c.Service.Pipelines["metrics/kubelet_throttling"] = pushed(receiverKubeletThrottling, addThrottlingProcessors(c)...)
}

// keepKubeletAsIs Station 收到 kubelet 的用量时，只留它自己带来的那几个资源属性。
//
// 它和应用的指标走同一条管道，那条会按 Pod 补上工作负载、启动时间、镜像标签（见 attachPodInfo）；kubelet 的用量从来没有这几列，
// 容量与曲线的查询也不用。补上的话每行多出一倍的属性，还会和以前入库的长得不一样。
func keepKubeletAsIs() transform {
	own := []string{"k8s.node.name", "k8s.pod.uid", metricnames.KubeletAttrNamespace, metricnames.KubeletAttrPod, metricnames.KubeletAttrContainer, metricnames.KubeletAttrPVC}
	return transform{ErrorMode: ignoreErrors, Metrics: []statementsGroup{{Context: "resource", Statements: []string{
		`keep_keys(attributes, ["` + strings.Join(own, `", "`) + `"]) where attributes["` + sourceAttribute + `"] == "` + sourceKubelet + `"`,
	}}}}
}
