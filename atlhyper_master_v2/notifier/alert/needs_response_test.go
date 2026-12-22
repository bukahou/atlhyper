package alert

import "testing"

// 要人响应的通知：开始、升级、复发、反复、重复提醒算；恢复不算，认不出的种类不算
func TestKind_NeedsResponse(t *testing.T) {
	for kind, want := range map[Kind]bool{
		KindFiring: true, KindEscalated: true, KindRecurred: true, KindFlapping: true, KindRepeat: true, KindReoccurring: true,
		KindResolved: false, "": false, "owner_claimed": false,
	} {
		if got := kind.NeedsResponse(); got != want || NeedsResponseKind(string(kind)) != want {
			t.Errorf("%q：%v，期望 %v", kind, got, want)
		}
	}
}
