// read.go 直接读存着的一个小时（持续变差的检测拿它当平时）：只读库，不向 Agent 要；没备好的如实说没有。

package hourstats

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// ServicesHour 一个集群的这个整点小时里各服务的统计；服务的那一份还没备好时为 nil
func (s *Service) ServicesHour(ctx context.Context, clusterID string, hour time.Time) (*cluster.ServicesHour, error) {
	hour = hour.UTC().Truncate(time.Hour)
	services, ok, err := s.storedPart(ctx, clusterID, apm.HourPartServices, hour)
	if err != nil || !ok {
		return nil, err
	}
	out := &cluster.ServicesHour{}
	if services.Traces != nil {
		out.Services = services.Traces.Services
	}
	logs, ok, err := s.storedPart(ctx, clusterID, partLogs, hour)
	if err != nil {
		return nil, err
	}
	if out.LogsStored = ok; ok && logs.Logs != nil {
		out.Logs = logs.Logs.Levels
	}
	return out, nil
}

// OperationsHour 一个集群的这个整点小时里各服务各接口的统计；那一份还没备好时 ok 为假
func (s *Service) OperationsHour(ctx context.Context, clusterID string, hour time.Time) ([]apm.HourOperation, bool, error) {
	p, ok, err := s.storedPart(ctx, clusterID, apm.HourPartOperations, hour.UTC().Truncate(time.Hour))
	if err != nil || !ok || p.Traces == nil {
		return nil, ok, err
	}
	return p.Traces.Operations, true, nil
}

// storedPart 存着的一份、一个整点；没存着（或是旧取法的）时 ok 为假
func (s *Service) storedPart(ctx context.Context, clusterID, part string, hour time.Time) (p hourPayload, ok bool, err error) {
	if _, stored := s.lookup(clusterID, part, hour.Unix()); !stored {
		return p, false, nil
	}
	rows, err := s.repo.Load(ctx, clusterID, part, hour, hour.Add(time.Hour))
	if err != nil {
		return p, false, fmt.Errorf("读按小时的统计: %w", err)
	}
	for i := range rows {
		if rows[i].Scheme != schemeOf(part) || !rows[i].Hour.Equal(hour) {
			continue
		}
		if len(rows[i].Payload) == 0 { // 存着，但这一小时没有数据
			return p, true, nil
		}
		if p, err = unpack[hourPayload](rows[i].Payload); err != nil {
			return p, false, fmt.Errorf("解开按小时的统计: %w", err)
		}
		return p, true, nil
	}
	return p, false, nil
}
