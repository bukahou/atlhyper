package machines

import (
	"context"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/alertcond"
	"AtlHyper/atlhyper_master_v2/machines/scripts"
)

// troubles 一轮里各台机器上的东西怎样（alertcond.MachineTroubles）
type troubles struct {
	all     []aiops.MachineTrouble
	scripts map[string]scripts.Now // 「集群/机器」
}

// MachineTroubles 各台机器上的脚本现在的事
func (s *Service) MachineTroubles() alertcond.MachineTroubles {
	ctx := context.Background()
	out := &troubles{scripts: map[string]scripts.Now{}}
	for _, m := range s.registry.list("") {
		now := s.scripts.Now(ctx, m.ID, m.CreatedAt)
		out.scripts[m.ClusterID+"/"+m.Name] = now
		for detector, list := range map[string][]*aiops.ScriptTrouble{aiops.DetectorScriptFailed: now.Failed, aiops.DetectorScriptLate: now.Late} {
			for _, one := range list {
				one.Machine = m.Name
				out.all = append(out.all, aiops.MachineTrouble{Detector: detector, ClusterID: m.ClusterID, Kind: aiops.EntityMachineScript,
					Target: aiops.MachineItemName(m.Name, one.Script), Since: one.Since, Value: max(one.Failures, 1), Script: one})
			}
		}
	}
	return out
}

func (t *troubles) All() []aiops.MachineTrouble { return t.all }

// Over 机器已经拿掉了的，上面的东西也算没有了
func (t *troubles) Over(_, clusterID, target string) (over string, known bool) {
	machine, item := aiops.SplitMachineItem(target)
	now, ok := t.scripts[clusterID+"/"+machine]
	if !ok {
		return aiops.ScriptOverGone, true
	}
	return now.Over(item)
}
