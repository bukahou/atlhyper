// Package outside 不在 K8s 里的机器上，atlhyper-agent 怎么跑（atlhyper-agent machine）：一台一个进程、一个 systemd 服务。
//
// 收什么由主控说（machine.Plan），隔一会儿去看一次，变了自己换；这台机器上读不读得了、口开在哪由自己看（look.go），合起来生成配置（machineconfig）。
// 分三块，各是一个采集器，各自起停（part.go）：
//
//	machine  机器自己的指标、脚本、系统日志、点名的文件
//	docker   在跑的容器与它们的日志；Docker 没有在跑就停着等
//	apps     应用用 OpenTelemetry 送来的
//
// Mac 上只有第一块，里面也只有指标与点名的文件（system.go）。
//
// 权限由安装脚本给（atlhyper_master_v2/machines/install.sh）：自己要不来的，报给主控说要再跑一次命令。
package outside
