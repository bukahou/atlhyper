package apm

import "strings"

// appMetricFamilies 应用（各语言的 OTel SDK 与自动接入）自己会送的指标：请求、调用、连接池、运行时、模型调用。
// 名字照 OpenTelemetry 语义约定，以这些开头的都是应用的；节点、入口、K8s 与采集器自己的没有一个这样开头
var appMetricFamilies = []string{
	"http.server.", "http.client.", "rpc.", "db.client.", "messaging.", "gen_ai.", "mcp.",
	"go.", "jvm.", "nodejs.", "v8js.", "cpython.", "dotnet.", "aspnetcore.", "kestrel.", "signalr.", "process.runtime.",
}

// IsAppMetric 这个名字是不是应用该有的指标。给不可信的来源（外面的机器上的应用）用：别的名字会被当成集群自己的
func IsAppMetric(name string) bool {
	for _, family := range appMetricFamilies {
		if strings.HasPrefix(name, family) {
			return true
		}
	}
	return false
}
