//go:build race

package sustained

// seeds 每种流量放几份随机数：带着竞态检测（-race）慢几十倍，只放一份
func seeds(uint64) uint64 { return 1 }
