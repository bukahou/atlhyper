package timeptr

import (
	"testing"
	"time"
)

func TestOrNilAndOrZero(t *testing.T) {
	if got := OrNil(time.Time{}); got != nil {
		t.Errorf("零值给了 %v，要 nil", got)
	}
	if got := OrZero(nil); !got.IsZero() {
		t.Errorf("nil 给了 %v，要零值", got)
	}
	at := time.Date(2030, 1, 2, 3, 4, 5, 6, time.FixedZone("JST", 9*3600))
	ptr := OrNil(at)
	if ptr == nil || *ptr != at || OrZero(ptr) != at {
		t.Errorf("来回一趟变了：%v", ptr)
	}
}
