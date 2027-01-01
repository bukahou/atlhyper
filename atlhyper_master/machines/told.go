package machines

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/metrics"
)

// SilentMachines 现在没有声音的几起，写成检测要的样子（alertcond.SilentMachineSource）
func (s *Service) SilentMachines() []aiops.MachineSilence {
	episodes := s.Episodes()
	out := make([]aiops.MachineSilence, 0, len(episodes))
	for _, e := range episodes {
		names := make([]string, len(e.Silent))
		for i, m := range e.Silent {
			names[i] = m.Name
		}
		one := aiops.MachineSilence{ClusterID: e.ClusterID, Lead: e.Lead, SilentMachines: aiops.SilentMachines{All: e.All, Since: e.Since}.Named(names)}
		if len(e.Silent) == 1 {
			one.LastSeenAt, one.DiskPct = e.Silent[0].LastSeenAt, diskOf(s.LastReading(e.Silent[0]))
		}
		out = append(out, one)
	}
	return out
}

func diskOf(reading *metrics.NodeMetrics) *float64 {
	if reading == nil {
		return nil
	}
	if d := reading.GetPrimaryDisk(); d != nil {
		used := d.UsagePct
		return &used
	}
	return nil
}
