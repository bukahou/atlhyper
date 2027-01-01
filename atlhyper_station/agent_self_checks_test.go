package atlhyper_station

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	checkquery "AtlHyper/atlhyper_station/repository/ch/query/check"
	"AtlHyper/atlhyper_station/sdk"
	snapshotsvc "AtlHyper/atlhyper_station/service/snapshot"
	"AtlHyper/common/logger/loggertest"
)

// contractQuery 契约自检的头一条
const contractQuery = "SELECT DISTINCT SpanKind"

// lateStore 过了 upAt 才连得上的 ClickHouse；记下契约自检与体检（不是「就绪没有」那一句）头一次来查的时刻
type lateStore struct {
	upAt time.Time

	mu                    sync.Mutex
	contract, conformance time.Time
}

func (s *lateStore) Query(_ context.Context, q string, _ ...any) (sdk.Rows, error) {
	s.mu.Lock()
	switch {
	case strings.HasPrefix(q, "SELECT 1 FROM "):
	case strings.HasPrefix(q, contractQuery) && s.contract.IsZero():
		s.contract = time.Now()
	case s.conformance.IsZero():
		s.conformance = time.Now()
	}
	s.mu.Unlock()
	if time.Now().Before(s.upAt) {
		return nil, errors.New("connection refused")
	}
	return noRows{}, nil
}
func (s *lateStore) QueryRow(context.Context, string, ...any) sdk.Row { return noRows{} }
func (s *lateStore) Close() error                                     { return nil }

type noRows struct{}

func (noRows) Next() bool        { return false }
func (noRows) Scan(...any) error { return errors.New("没有行") }
func (noRows) Err() error        { return nil }
func (noRows) Close() error      { return nil }

// 存储起了七分钟：体检在它就绪之后马上做，不是失败一次再等十分钟；契约自检要等的那一会儿也从就绪起算，
// 不然存储一起来就查，各台节点上的 Agent 还没送到，会报成没有采
func TestSelfChecks_WaitForStore(t *testing.T) {
	loggertest.CaptureExport(t)
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		client := &lateStore{upAt: start.Add(7 * time.Minute)}
		ctx, cancel := context.WithCancel(t.Context())
		conformance := snapshotsvc.NewConformanceChecker(checkquery.NewConformanceRepository(client), nil)
		a := &Agent{chClient: client, store: checkquery.NewStoreGate(client), contractDelay: 5 * time.Minute, conformance: conformance}
		a.startSelfChecks(ctx)
		time.Sleep(13 * time.Minute)
		cancel()
		synctest.Wait()
		for name, check := range map[string]struct {
			at   time.Time
			want time.Duration
		}{"体检": {client.conformance, 7 * time.Minute}, "契约自检": {client.contract, 12 * time.Minute}} {
			if waited := check.at.Sub(start); waited < check.want || waited > check.want+storeRetry {
				t.Errorf("%s应当在启动后 %v 做，实际在 %v", name, check.want, waited)
			}
		}
	})
}
