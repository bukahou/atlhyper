package probe

import "testing"

func TestConcurrencyFor(t *testing.T) {
	for n, want := range map[int]int{0: minConcurrency, 3: minConcurrency, 20: 20, 64: 64, 200: maxConcurrency} {
		if got := concurrencyFor(n); got != want {
			t.Errorf("concurrencyFor(%d) = %d, want %d", n, got, want)
		}
	}
}
