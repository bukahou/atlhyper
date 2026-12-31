package mac

// memory 照「活动监视器」的算法：
//
//	已使用 = App 内存（内部页 − 可清除的）+ 联动 + 被压缩
//	已缓存的文件 = 文件页 + 可清除的，系统要用时随时收回
//
// 几个词的意思见 Apple 的「在 Mac 上的活动监视器中查看内存使用情况」（support.apple.com/guide/activity-monitor/actmntr1004），
// 各是哪几个计数见 xnu 的 osfmk/mach/vm_statistics.h（struct vm_statistics64）。
//
// 换页的两个计数不送：库里叫 swapped_in、swapped_out 的是 pageins、pageouts，读一个程序、一个文件进来也算在里面
func (r reading) memory(out reading) {
	read := func(field string) float64 {
		value, _ := r.value("node_memory_" + field)
		return value
	}
	total, ok := r.value("node_memory_total_bytes")
	if !ok || total <= 0 {
		return
	}
	used := max(read("internal_bytes")-read("purgeable_bytes"), 0) + read("wired_bytes") + read("compressed_bytes")
	available := max(total-used, 0)
	free := min(read("free_bytes"), available)
	out.gauge("node_memory_MemTotal_bytes", total)
	out.gauge("node_memory_MemAvailable_bytes", available)
	out.gauge("node_memory_MemFree_bytes", free)
	out.gauge("node_memory_Cached_bytes", available-free)
	// 交换区的大小由系统随用随加：用掉的占多少说明不了什么，主控不拿它判断
	swap := read("swap_total_bytes")
	out.gauge("node_memory_SwapTotal_bytes", swap)
	out.gauge("node_memory_SwapFree_bytes", max(swap-read("swap_used_bytes"), 0))
}
