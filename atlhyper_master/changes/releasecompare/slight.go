package releasecompare

import "AtlHyper/atlhyper_master/shared/model"

// slight.go 高过了平时、可是只慢了几毫秒的：每个请求不到一毫秒的服务，差零点几毫秒就是平时的一倍半，谁也感觉不到。

// noticeableMs 至少慢这么多毫秒才算变慢。再大就会漏掉真的翻倍的：P95 从 15 到 30 毫秒只差 15 毫秒，而一次页面打开常常要调它好几次
const noticeableMs = 10

// slightlySlower 这一段比发布前（before；没有可比的为 nil，和平时 P99 的上沿比）只慢了不到 noticeableMs：中位数、P95、P99 都是
func slightlySlower(w, before *model.ReleaseWindow, high float64) bool {
	if before == nil {
		return w.P99Ms-high < noticeableMs
	}
	return max(w.P50Ms-before.P50Ms, w.P95Ms-before.P95Ms, w.P99Ms-before.P99Ms) < noticeableMs
}
