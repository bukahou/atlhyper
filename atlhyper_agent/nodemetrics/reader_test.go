package nodemetrics

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// 一次读不回来（断了的网络盘）：到时限就不等，下一次照样读得到
func TestReader_StuckReadDoesNotBlockTheNext(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	calls := make(chan struct{}, 1)
	calls <- struct{}{}
	r := newReader(prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
		select {
		case <-calls: // 第一次卡住
			<-release
		default:
		}
		return []*dto.MetricFamily{{}}, errors.New("有一项没读成")
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.read(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("卡住的那一次回 %v，要到时限", err)
	}
	result, err := r.read(context.Background())
	if err != nil || len(result.families) != 1 || result.err == nil {
		t.Fatalf("下一次：%+v，%v；要读成了的与没读成的原因都在", result, err)
	}
}

// 一直读不回来时不越攒越多；回来了的不占位
func TestReader_StuckReadsAreBounded(t *testing.T) {
	release := make(chan struct{})
	r := newReader(prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) { <-release; return nil, nil }))
	done, cancel := context.WithCancel(context.Background())
	cancel()
	for range maxStuckReads {
		if _, err := r.read(done); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	if _, err := r.read(done); !errors.Is(err, errTooManyStuck) {
		t.Fatalf("第 %d 次回 %v，要不再读", maxStuckReads+1, err)
	}
	close(release)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := r.read(context.Background()); err == nil {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("都回来了之后还是 %v", err)
		}
	}
}
