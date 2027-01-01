// Package metricnames 采集器写什么、查询认什么的名字：指标名、属性名、抓取任务名。
//
// 采集器的配置（common/collectorconfig）与查库的（atlhyper_agent_v2/repository/ch/query）各在一边，名字对不上时查出来是空的、没有报错，
// 所以两边都引用这里的，⛔ 不各写一份。节点指标的清单在 model_v3/metrics（NodeExporterMetrics）。
package metricnames
