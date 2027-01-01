package infra

import (
	"cmp"
	"slices"
	"strings"
	"time"

	servicesquery "AtlHyper/atlhyper_master/api/query/services"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/machine"
)

const (
	// shownServiceFor 机器页列最近这么久跑在上面的服务
	shownServiceFor = 24 * time.Hour
	// bytesPerSpan 一段链路大约多大，说「约几段」用
	bytesPerSpan = 500
)

// appBytesPerMinute 每种应用数据一台机器每分钟最多存多少
var appBytesPerMinute = map[string]int64{machine.AppTraces: machine.MaxAppTraceBytesPerMinute, machine.AppMetrics: machine.MaxAppMetricBytesPerMinute, machine.AppLogs: machine.MaxAppLogBytesPerMinute}

// machineApps 一台机器上的应用：往哪里送、跑着哪些服务、丢了多少
func machineApps(m machines.Machine, snap *cluster.ClusterSnapshot, drops []machine.AppDrop, now time.Time) model.MachineApps {
	out := model.MachineApps{Services: []model.MachineService{}, Drops: []model.MachineAppDrop{}, SpansPerMinute: machine.MaxAppTraceBytesPerMinute / bytesPerSpan / 1000 * 1000}
	if in := m.Installed; in != nil && in.Apps == machines.ReadOK && m.Collect.Apps {
		out.Receiver = &model.MachineAppReceiver{HTTPPort: in.AppsHTTP, GRPCPort: in.AppsGRPC, DockerAddress: in.AppsDocker}
	}
	for _, d := range drops {
		out.Drops = append(out.Drops, model.MachineAppDrop{Kind: d.Kind, Items: d.Items, Bytes: d.Bytes, LastAt: stampOf(d.LastAt), BytesPerMinute: appBytesPerMinute[d.Kind]})
	}
	if snap == nil || snap.OTel == nil {
		return out
	}
	rows := map[apm.ServiceRef]*apm.APMService{}
	for i := range snap.OTel.APMServices {
		rows[snap.OTel.APMServices[i].Ref()] = &snap.OTel.APMServices[i]
	}
	for _, s := range snap.OTel.OutsideServices {
		if !slices.Contains(s.Machines, m.Name) || now.Sub(s.LastSeen) > shownServiceFor {
			continue
		}
		one := model.MachineService{Name: s.Name, Namespace: s.Namespace, Environment: s.Environment, LastSeenAt: stampOf(s.LastSeen), AlsoOn: []string{}}
		for _, name := range s.Machines {
			if name != m.Name {
				one.AlsoOn = append(one.AlsoOn, name)
			}
		}
		if a := rows[s.ServiceRef]; a != nil {
			one.Traced, one.RPS, one.ErrorPct, one.P95Ms = true, a.RPS, servicesquery.Round2((1-a.SuccessRate)*100), a.P95Ms
		}
		out.Services = append(out.Services, one)
	}
	slices.SortStableFunc(out.Services, func(a, b model.MachineService) int {
		return cmp.Or(cmp.Compare(b.RPS, a.RPS), strings.Compare(b.LastSeenAt, a.LastSeenAt))
	})
	return out
}
