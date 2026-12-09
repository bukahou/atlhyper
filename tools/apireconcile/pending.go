package main

// pendingGaps 还没处理的差集（键见 gapKey：类别 + 方法 + 路径 → 原因）。只减不增：
// -check 时不在这里的差集算新差集（CI 失败），在这里却已经不是差集的条目也算失败（处理完要删掉）。
// 新出现的差集先想清楚：页面该调 → 接上；本来就不该由页面调 → 进 no_ui.go；一时定不了才进这里并写明原因
var pendingGaps = map[string]string{
	"not_called GET /api/v2/observe/metrics/pods/{namespace}/{name}/series": "单个 Pod 的 CPU / 内存曲线页面还没接（资源抽屉与事件成员表的 Pod 可放）；等曲线数据（kubelet 统计）修好再接",
}
