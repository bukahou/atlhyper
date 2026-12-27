package insight

// 事件开始前后几分钟里有节点的网口断过：只说同一时刻，不说是它引起的
const (
	CodeIncidentNICDropped      = "incident.nic_dropped"       // {node, count, at}：断过几次，现在连着；at 是最早的一次
	CodeIncidentNICDown         = "incident.nic_down"          // {node, at}：断了还没连回来
	CodeIncidentNICDroppedNodes = "incident.nic_dropped_nodes" // {count, at}：好几台节点的都断过
)
