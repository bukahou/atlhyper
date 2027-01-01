package collectorconfig

import "AtlHyper/common/metricnames"

// 存储卷还剩多少：抓 kubelet 自己的 /metrics，里面只有 PVC 的卷，一个 PVC 一条，带着命名空间与 PVC 的名字。
//
// 为什么不用 kubeletstats 顺带取（见 kubeletStats）：它报的是每个 Pod 的每一个卷（ConfigMap、Secret、emptyDir 都算，
// 一台机器上百个），而且不说是哪个 PVC。要它说出来就得多调 kubelet 的 /pods，在没有细粒度 kubelet 授权的版本上要 nodes/proxy，
// 那等于能进任何 Pod。这里只要 nodes/metrics。
//
// kubelet 不报 hostPath 的卷（自己装的 local-path 默认建的就是它）；local 的卷（k3s 自带的 local-path 建的）报的是所在那块盘一共用了多少。

const receiverKubeletVolumes = "prometheus/kubelet_volumes"

const (
	processorVolumeFilter = "filter/kubelet_volumes"
	processorVolumeNames  = "transform/kubelet_volumes"
	processorVolumeGroup  = "groupbyattrs/kubelet_volumes"
)

// kubelet 给这几个指标带的标签
const (
	kubeletLabelNamespace = "namespace"
	kubeletLabelClaim     = "persistentvolumeclaim"
)

// ServiceAccountToken 服务账号的令牌，K8s 会定期换，采集器每次抓都重新读
const ServiceAccountToken = "/var/run/secrets/kubernetes.io/serviceaccount/token"

// kubeletVolumesJob 抓谁由调用的一方填；不核对证书的理由同 kubeletStats
func kubeletVolumesJob() scrapeJob {
	return scrapeJob{
		JobName:       "kubelet-volumes",
		Interval:      shortDuration(kubeletVolumesInterval),
		Scheme:        "https",
		Authorization: &scrapeAuthorization{CredentialsFile: ServiceAccountToken},
		TLS:           &scrapeTLS{InsecureSkipVerify: true},
		MetricRelabel: []relabelRule{keepMatching(anyOf(kubeletNames(metricnames.KubeletVolumeMetrics)), labelMetricName)},
	}
}

// nameVolumeUsage 换成容量查询认的名字，与别的 kubelet 用量同一套写法；换一种采集方式时改这里，不改查询
func nameVolumeUsage() transform {
	return transform{ErrorMode: ignoreErrors, Metrics: []statementsGroup{
		{Context: "datapoint", Statements: []string{
			`set(attributes["` + metricnames.KubeletAttrNamespace + `"], attributes["` + kubeletLabelNamespace + `"])`,
			`set(attributes["` + metricnames.KubeletAttrPVC + `"], attributes["` + kubeletLabelClaim + `"])`,
			`delete_key(attributes, "` + kubeletLabelNamespace + `")`,
			`delete_key(attributes, "` + kubeletLabelClaim + `")`,
		}},
		{Context: "metric", Statements: renamed(metricnames.KubeletVolumeMetrics)},
		{Context: "resource", Statements: []string{dropScrapeIdentity}},
	}}
}

// groupByAttributes 把数据点上的这几个属性挪到资源上，值不同的分成不同的资源
type groupByAttributes struct {
	Keys []string `json:"keys"`
}

// addVolumeProcessors 从抓到的到能入库的，返回依次经过哪几个处理。
// 抓来的一台机器上全部的卷在同一个资源下，而查询按资源属性认 PVC，所以要分开
func addVolumeProcessors(c *config) []string {
	c.Processors[processorVolumeFilter] = keepScraped(kubeletNames(metricnames.KubeletVolumeMetrics)) // 一个卷换到别的机器上之后，原来那台会补一个「没有读数」的点
	c.Processors[processorVolumeNames] = nameVolumeUsage()
	c.Processors[processorVolumeGroup] = groupByAttributes{Keys: []string{metricnames.KubeletAttrNamespace, metricnames.KubeletAttrPVC}}
	return []string{processorVolumeFilter, processorVolumeNames, processorVolumeGroup}
}

// addKubeletVolumes 由 Station 去抓：按机器发现，地址就是那台机器的 kubelet。单独一条管道，只写 ClickHouse
func addKubeletVolumes(c *config) {
	job := kubeletVolumesJob()
	job.Discovery = []k8sDiscovery{{Role: "node"}}
	c.Receivers[receiverKubeletVolumes] = scrape(job)
	c.Service.Pipelines["metrics/kubelet_volumes"] = pipeline{
		Receivers:  []string{receiverKubeletVolumes},
		Processors: append(append([]string{processorMemory}, addVolumeProcessors(c)...), processorResource),
		Exporters:  []string{exporterClickHouseMetrics},
	}
}
