package atlhyper_master_v2

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 一台节点磁盘快满、那台的 Agent 随后没了：事件停在原处，写明这台的读数断了、最后一次什么时候；主控中间重启也一样。
// 读数回来、磁盘已经清了：才写成恢复
func TestNodeReadings_GoneIsNotFixed(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(map[bool]string{false: "主控没重启", true: "主控中间重启"}[restart], func(t *testing.T) {
			t.Parallel()
			state := func(p *detectionPlay) *aiops.Incident {
				all, _, err := p.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{ClusterID: "east", Limit: 20})
				p.must(err)
				for _, inc := range all {
					if inc.Subject == "_cluster/node/node-2" {
						return inc
					}
				}
				t.Fatal("节点没开事件")
				return nil
			}
			playDetection(t, detectionScenario{name: "节点的读数断了，主控重启 " + map[bool]string{false: "没有", true: "有"}[restart], group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
				n := p.w.node("node-2")
				n.disk = 96
				p.live(20 * time.Minute)
				last := time.Now()
				n.blind = true
				p.live(5 * time.Minute)
				if restart {
					p.masterDown(30 * time.Second)
				}
				p.live(35 * time.Minute)
				inc := state(p)
				if inc.State != aiops.StateWarning && inc.State != aiops.StateIncident {
					t.Errorf("读数断着，写成了 %s", inc.State)
				}
				if g := inc.EvidenceGaps; len(g) != 1 || g[0].Source != aiops.SourceNodeReadings || g[0].LastSuccessAt == nil || g[0].LastSuccessAt.Sub(last).Abs() > 2*time.Minute {
					t.Errorf("没写明这台的读数断了、最后一次在 %s：%+v", last.Format("15:04"), g)
				}
				n.blind, n.disk = false, 0
				p.live(20 * time.Minute)
				if inc := state(p); inc.State != aiops.StateRecovery && inc.State != aiops.StateStable || len(inc.EvidenceGaps) != 0 {
					t.Errorf("读数回来、已经清了：%s %+v", inc.State, inc.EvidenceGaps)
				}
			}})
		})
	}
}
