package metrics

// Active 在用、不是回环的网卡：节点的网络吞吐只算这些
func (n NodeNetwork) Active() bool { return n.Up && n.Interface != "lo" }

// ActiveBytesPerSec 在用网卡收 + 发之和（字节 / 秒）
func (m *NodeMetrics) ActiveBytesPerSec() (rx, tx float64) {
	for _, n := range m.Networks {
		if n.Active() {
			rx += n.RxBytesPerSec
			tx += n.TxBytesPerSec
		}
	}
	return rx, tx
}
