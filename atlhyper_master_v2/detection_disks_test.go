package atlhyper_master_v2

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

// 数据盘：快满了的该说，很满但不动的、拔走的不该说，挂在几处的只说一次

// sceneDisk 一块数据盘：挂在哪几处、多大、什么时候用到百分之几
type sceneDisk struct {
	device string
	mounts []string
	total  int64
	used   func(now time.Time) float64
	gone   bool // 拔走了
}

func (d *sceneDisk) rows(now time.Time) []metrics.NodeDisk {
	if d.gone {
		return nil
	}
	var out []metrics.NodeDisk
	pct := d.used(now)
	for _, mount := range d.mounts {
		out = append(out, metrics.NodeDisk{Device: d.device, MountPoint: mount, FSType: "ext4", TotalBytes: d.total, AvailBytes: int64((100 - pct) / 100 * float64(d.total)), UsagePct: pct, WriteIOPS: 5, AwaitWriteMs: 8})
	}
	return out
}

func (n *sceneNode) addDataDisks(out *cluster.OTelSnapshot, at int, now time.Time) {
	for _, d := range n.data {
		out.MetricsNodes[at].Disks = append(out.MetricsNodes[at].Disks, d.rows(now)...)
	}
}

func (w *sceneWorld) hasDataDisks() bool {
	return slices.ContainsFunc(w.nodes, func(n *sceneNode) bool { return len(n.data) > 0 })
}

// dailyDisks 假集群给得出各块盘每天最多用到多少
type dailyDisks interface {
	hasDataDisks() bool
	dailyDisks(now time.Time) []metrics.NodeDiskDay
}

func (w *sceneWorld) dailyDisks(now time.Time) []metrics.NodeDiskDay {
	var out []metrics.NodeDiskDay
	for _, n := range w.nodes {
		for _, d := range n.data {
			for day := 7; day >= 0 && !d.gone; day-- {
				at := now.UTC().AddDate(0, 0, -day)
				if end := at.Truncate(24 * time.Hour).Add(24*time.Hour - time.Second); end.Before(now) {
					at = end
				}
				out = append(out, metrics.NodeDiskDay{Node: n.name, Mount: "/", Device: "/dev/sda2", FSType: "ext4", Day: at.Format(time.DateOnly), MaxPct: 48, TotalBytes: 400 << 30})
				for _, mount := range d.mounts {
					out = append(out, metrics.NodeDiskDay{Node: n.name, Mount: mount, Device: d.device, FSType: "ext4", Day: at.Format(time.DateOnly), MaxPct: d.used(at), TotalBytes: d.total})
				}
			}
		}
	}
	return out
}

// dailyDiskRunner 容量预测要的每天最大值；申请的与实际用的这里不看
type dailyDiskRunner struct{ dailyDisks }

func (r dailyDiskRunner) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	var answer any = []metrics.ContainerUsage{}
	if req.Params["sub_action"] == command.MetricsCapacityDaily {
		answer = metrics.CapacityDaily{Nodes: []metrics.NodeMemoryDay{}, Volumes: []metrics.VolumeDay{}, Disks: r.dailyDisks.dailyDisks(time.Now())}
	}
	body, err := json.Marshal(answer)
	return &command.Result{Success: true, Output: string(body)}, err
}

// dataDisk 给 node-2 插一块数据盘：从 from 起每天涨 perDay 个百分点；挂在两处
func dataDisk(from, perDay float64) func(w *sceneWorld) {
	return func(w *sceneWorld) {
		w.keep("catalog", "orders", "report")
		start := time.Now()
		w.node("node-2").data = []*sceneDisk{{device: "/dev/sdb1", mounts: []string{"/media/alice/DATA", "/data"}, total: 8 << 40,
			used: func(now time.Time) float64 { return min(from+perDay*now.Sub(start).Hours()/24, 100) }}}
	}
}

var onDataDisk = []string{"_cluster/node_disk/node-2/data"}

var diskScenes = []detectionScenario{
	{
		name: "数据盘在涨，照这样十来天就满", group: groupFault, usual: shortUsual, world: dataDisk(20, 0), // 约 12 天；挂在两处，只该开一起
		want: detectionAnswer{on: onDataDisk, within: 15 * time.Minute, tell: true, toldWithin: 20 * time.Minute, firstSays: "/data", notices: 1},
		play: func(p *detectionPlay) {
			since := time.Now()
			p.w.node("node-2").data[0].used = func(now time.Time) float64 { return min(max(50+4*now.Sub(since).Hours()/24, 20), 100) }
			p.live(2 * time.Hour)
		},
	},
	{
		name: "数据盘一下写到只剩百分之三，清掉就好", group: groupFault, usual: shortUsual, world: dataDisk(70, 0),
		want: detectionAnswer{on: onDataDisk, within: 5 * time.Minute, tell: true, toldWithin: 10 * time.Minute, firstSays: "/data", notices: 2, recovers: true},
		play: func(p *detectionPlay) {
			d := p.w.node("node-2").data[0]
			before := d.used
			d.used = func(time.Time) float64 { return 97 }
			p.live(time.Hour)
			d.used = before
			p.heal()
			p.steady(time.Hour)
		},
	},
	{
		name: "数据盘用了九成多，一直不动", group: groupNormal, usual: shortUsual, world: dataDisk(93, 0),
		play: func(p *detectionPlay) { p.live(3 * time.Hour) },
	},
	{
		name: "移动硬盘插着用了一阵又拔走", group: groupNormal, usual: shortUsual, world: dataDisk(80, 0.1),
		play: func(p *detectionPlay) {
			p.w.node("node-2").data[0].gone = true
			p.live(2 * time.Hour)
		},
	},
}

// 正在说的那块盘拔走了：事件说得出是哪台的哪一块，拔走之后不再说它
func TestDetection_DiskPulledWhileTold(t *testing.T) {
	playDetection(t, detectionScenario{name: "正在说的盘拔走了", group: groupFault, usual: shortUsual, world: dataDisk(97, 0), play: func(p *detectionPlay) {
		p.live(20 * time.Minute)
		inc := p.openOne(t, onDataDisk[0])
		if inc.Detector == nil || inc.What == nil || inc.What.Disk == nil || inc.What.Disk.Mount != "/data" || inc.What.Disk.Host != "node-2" {
			t.Fatalf("说不出是哪台的哪一块：%+v", inc.What)
		}
		p.w.node("node-2").data[0].gone = true
		p.live(20 * time.Minute)
		if inc, err := p.engine.GetIncidentDetail(context.Background(), inc.ID); err != nil || inc.State != aiops.StateRecovery && inc.State != aiops.StateStable {
			t.Errorf("拔走了，还说着：%s %v", inc.State, err)
		}
	}})
}
