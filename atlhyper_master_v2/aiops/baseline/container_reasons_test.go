package baseline

import "testing"

// 设置页列出的原因与判分一一对应：新加一种原因却没登记分数（落到默认 0.5）时这里失败
func TestContainerAnomalyReasons_AllScored(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range ContainerAnomalyReasons {
		if seen[r] {
			t.Errorf("原因 %s 重复", r)
		}
		seen[r] = true
		if deterministicScore(r) == deterministicScore("") {
			t.Errorf("原因 %s 没有登记分数", r)
		}
	}
}
