package incident

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

var errDiskFull = errors.New("disk I/O error")

// halfReadableRepo 事件的几张表里有一张读不出
type halfReadableRepo struct {
	database.AIOpsIncidentRepository
	broken string
}

func (r halfReadableRepo) GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error) {
	if r.broken == "事件" {
		return nil, errDiskFull
	}
	return r.AIOpsIncidentRepository.GetByID(ctx, id)
}

func (r halfReadableRepo) GetEntities(ctx context.Context, id string) ([]*database.AIOpsIncidentEntity, error) {
	if r.broken == "成员" {
		return nil, errDiskFull
	}
	return r.AIOpsIncidentRepository.GetEntities(ctx, id)
}

func (r halfReadableRepo) GetTimeline(ctx context.Context, id string) ([]*database.AIOpsIncidentTimeline, error) {
	if r.broken == "时间线" {
		return nil, errDiskFull
	}
	return r.AIOpsIncidentRepository.GetTimeline(ctx, id)
}

func (r halfReadableRepo) GetSignals(ctx context.Context, id string) ([]*database.AIOpsIncidentSignal, error) {
	if r.broken == "证据" {
		return nil, errDiskFull
	}
	return r.AIOpsIncidentRepository.GetSignals(ctx, id)
}

// 读详情时有一张表读不出：说读失败，不给一份缺成员 / 缺时间线的详情，也不说成没有这起事件
func TestGetIncident_ReadFailureIsNotEmptyDetail(t *testing.T) {
	s, repo := openSQLiteStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	if err := repo.CreateIncident(ctx, &database.AIOpsIncident{ID: "inc-1", ClusterID: "c1", State: string(aiops.StateIncident),
		Severity: "high", Subject: "shop/deployment/checkout", StartedAt: at, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if d, err := s.GetIncident(ctx, "inc-1"); err != nil || d == nil {
		t.Fatalf("都读得出时照常给：%+v %v", d, err)
	}
	if d, err := s.GetIncident(ctx, "inc-none"); err != nil || d != nil {
		t.Fatalf("没有的事件是空、不是错误：%+v %v", d, err)
	}
	for _, broken := range []string{"事件", "成员", "时间线", "证据"} {
		t.Run(broken, func(t *testing.T) {
			d, err := NewStore(halfReadableRepo{repo, broken}).GetIncident(ctx, "inc-1")
			if !errors.Is(err, errDiskFull) || d != nil {
				t.Errorf("应返回读失败：%+v %v", d, err)
			}
		})
	}
}
