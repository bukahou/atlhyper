package platformhealth

import (
	"context"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
)

var log = logger.Module("PlatformHealth")

// OpenIncidents 没关闭的事件（aiops.Engine 满足）
type OpenIncidents interface {
	OpenIncidents(ctx context.Context) ([]*aiops.Incident, error)
}

// Service 页面与 AI 看的「集群底层」：最近一次的判断，加上各行对象进行中的事件
type Service struct {
	reader    Reader
	incidents OpenIncidents
}

// NewService 创建
func NewService(reader Reader, incidents OpenIncidents) *Service {
	return &Service{reader: reader, incidents: incidents}
}

// PlatformHealth 一个集群的底层正不正常
func (s *Service) PlatformHealth(ctx context.Context, clusterID string) model.PlatformHealth {
	view := s.reader.View(clusterID)
	needs := false
	for _, row := range view.Rows {
		needs = needs || row.Subject != ""
	}
	if !needs {
		return view
	}
	open, err := s.incidents.OpenIncidents(ctx)
	if err != nil { // 各行照给，只是不带「看事件」
		log.Warn("读没关闭的事件失败，这一次不带事件号", "cluster", clusterID, "err", err)
		return view
	}
	for i, row := range view.Rows {
		for _, inc := range open {
			if row.Subject != "" && inc.ClusterID == clusterID && inc.Subject == row.Subject {
				view.Rows[i].IncidentID = inc.ID
				break
			}
		}
	}
	return view
}
