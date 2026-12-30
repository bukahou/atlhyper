// Package sender Agent 替应用转给 Station 时，在每份资源上写着是谁送来的。写的一方是 podintake，读的一方是 Station 的采集器配置
// （atlhyper_station/collectorconfig），读完就去掉，不入库。
//
// ⛔ 不写在 k8s.pod.ip 上：应用自己、客户自己的采集器也写这一项，盖掉的话就不知道它们说过什么；用机器网络的 Pod 地址与机器的一样，
// 写上去会认成那台机器上任意一个用机器网络的 Pod
package sender

import "time"

// Prefix 我们自己用的都以它开头；应用送来的里有的话先去掉
const Prefix = "_atl."

const (
	// PodIP 送来的那个 Pod 的地址。从机器自己的地址来的（用机器网络的 Pod）不写：Station 看连接也认不出是哪一个，两样要一致
	PodIP = Prefix + "pod_ip"
	// CreatedBefore 送来的那个 Pod 一定在这之前就建出来了。Agent 会替应用攒一阵，等转到时，那个地址可能已经给了一个新的 Pod
	CreatedBefore = Prefix + "pod_created_before"
)

// TimeLayout 时间写成这样，与认 Pod 的部件写的 k8s.pod.start_time 一样，可以直接按字比先后
const TimeLayout = "2006-01-02T15:04:05Z"

// ClockSlack 机器的时钟与 K8s 的（Pod 建出来的时刻由它写）最多差多少还算正常
const ClockSlack = 10 * time.Second
