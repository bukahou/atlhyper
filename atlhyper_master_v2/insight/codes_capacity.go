package insight

// 容量页（scope capacity）
const (
	CodeCapacityNone           = "capacity.none"            // {}：还没算过或没有可预测的对象
	CodeCapacityNothingSoon    = "capacity.nothing_soon"    // {}：照现在的涨法没有会用完的（估得出来的里面）
	CodeCapacityNotEnoughData  = "capacity.not_enough_data" // {days, minDays, left}：一项都估不出来，数据最多的有几天、满几天才估、还差几天
	CodeCapacityJustJumped     = "capacity.just_jumped"     // {}：一项都估不出来，都是刚跳上去、之后还没有数据
	CodeCapacityNotCounted     = "capacity.not_counted"     // {count}：另有几项估不出来，没算进「没有会用完的」
	CodeCapacityFirstVolume    = "capacity.first_volume"    // {namespace, name, pct, days}：最先用完的是这个存储卷
	CodeCapacityFirstNode      = "capacity.first_node"      // {name, pct, days}：最先用完的是这个节点的内存
	CodeCapacityFirstPods      = "capacity.first_pods"      // {pct, days}：最先用完的是集群可分配的内存（按申请量）
	CodeCapacityFirstDisk      = "capacity.first_disk"      // {name, mount, pct, days}：最先用完的是这个节点的系统盘
	CodeCapacityFirstMachine   = "capacity.first_machine"   // {name, mount, pct, days}：最先用完的是一台不在 K8s 里的机器的磁盘
	CodeCapacityFirstDataDisk  = "capacity.first_data_disk" // {name, mount, pct, days}：最先用完的是一台节点或机器的数据盘
	CodeCapacityFullDataDisk   = "capacity.full_data_disk"  // {name, mount}：这块数据盘已经写满
	CodeCapacityFullMachine    = "capacity.full_machine"    // {name, mount}：这台机器的磁盘已经写满
	CodeCapacityFullVolume     = "capacity.full_volume"     // {namespace, name}：这个存储卷已经满了
	CodeCapacityFullNode       = "capacity.full_node"       // {name}：这个节点的内存已经满了
	CodeCapacityFullPods       = "capacity.full_pods"       // {}：集群可分配的内存已经被申请满了
	CodeCapacityFullDisk       = "capacity.full_disk"       // {name, mount}：这个节点的系统盘已经用到满线
	CodeCapacityOverRequested  = "capacity.over_requested"  // {services, memBytes}：几个服务申请的内存比实际用的多出一倍以上、合计多占多少
	CodeCapacityUnderRequested = "capacity.under_requested" // {count}：几个工作负载申请不够或顶着上限
)
