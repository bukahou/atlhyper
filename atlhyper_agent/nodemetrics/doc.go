// Package nodemetrics 在进程里读这台机器的 CPU、内存、磁盘、网卡、温度，做成采集器的一个接收器（类型 node_metrics）。
//
// 读用的是 node_exporter 的官方库，不开端口、不经过网络。送出去的样子和「官方 node_exporter 1.8.2，由官方采集器的
// prometheus 接收器去抓」一模一样：指标名、标签、类型、单位、说明、资源属性都不能变，查询、检测、契约自检认的就是它们。
//
//	reader.go   打开哪几项、节点的文件从哪读；一次读太久时不等
//	hwmon.go    温度芯片的名字：新版在几个传感器共用一个设备时改了写法，改回来
//	points.go   读到的写成指标
//	receiver.go 接收器与它的设置
//	program_usage.go 每个程序用了多少，与机器的指标同一批送；怎么读在 programs/
//	disk_health.go 盘的健康：读另一个小程序写下的文件，见 atlhyper_agent/diskhealth
//	mac/        Mac 上读出来的换成 Linux 的名字与意思
package nodemetrics
