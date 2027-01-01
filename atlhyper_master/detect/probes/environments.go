package probes

import "AtlHyper/atlhyper_master/services/serviceidentity"

// envGroups 每个域名属于哪一组环境；读不到快照时都说不出来
func (s *Service) envGroups(clusterID string) map[string]string {
	if s.snaps == nil {
		return nil
	}
	snap, err := s.snaps.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil
	}
	return serviceidentity.NewEnvIndex(serviceidentity.SeenIn(snap)).OfHosts(snap.EntryRoutes())
}
