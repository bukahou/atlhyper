// Package readset 部件 node_metrics 有哪几种读法。单独一个包：生成配置的不用把 node_exporter 的库一起带进来。
package readset

// Set 读这台机器的哪几样
type Set string

const (
	Node    Set = ""        // 集群里的节点
	Machine Set = "machine" // 外面的机器：与节点一样，多一个系统的名字（node_os_info）与 Agent 自己用着多少内存，不写是哪台节点
	Scripts Set = "scripts" // 外面的机器上的脚本：systemd 的定时器，与 atlhyper-run 记下的
)

// 盘的健康由另一个小程序（atlhyper_agent/diskhealth）写在哪：外面的机器上、集群的节点上
const (
	MachineDisks = "/var/lib/atlhyper-machine-disks/health.json"
	NodeDisks    = "/var/lib/atlhyper-disks/health.json"
)
