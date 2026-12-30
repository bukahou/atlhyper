package machineintake

import (
	"time"

	"AtlHyper/atlhyper_agent_v2/service/machineintake/appshape"
	"AtlHyper/atlhyper_agent_v2/service/machineintake/quota"
	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/machine"
)

// AppsAddress 采集器收外面的机器上的应用数据的口，只听本机。与机器自己的分开：同一个口进来的指标，采集器分不出是谁的
const AppsAddress = "127.0.0.1:4320"

// appKind 应用的一种数据：怎么整理、在采集器那边是哪条路径、每分钟最多收多少
type appKind struct {
	name  string // machine.App*
	shape func(body []byte, encoding string, from appshape.Sender, now time.Time) (appshape.Batch, error)
	quota *quota.Quota
}

func newAppKinds() map[string]appKind {
	return map[string]appKind{
		agentproto.SignalAppTraces:  {machine.AppTraces, appshape.Traces, quota.NewQuota(machine.MaxAppTraceBytesPerMinute)},
		agentproto.SignalAppMetrics: {machine.AppMetrics, appshape.Metrics, quota.NewQuota(machine.MaxAppMetricBytesPerMinute)},
		agentproto.SignalAppLogs:    {machine.AppLogs, appshape.Logs, quota.NewQuota(machine.MaxAppLogBytesPerMinute)},
	}
}

// shapeApps 应用的数据整理过再交：去掉它自称的，超过上限的不收。outcome 不为空时这一批到此为止；没有交成的要 undo
func (f *Forwarder) shapeApps(kind appKind, b *agentproto.MachineBatch) (undo func(), outcome string) {
	now := time.Now()
	if b.ContentType != protobufType {
		return nil, agentproto.OutcomeRefused // 机器上的采集器送的都是这一种
	}
	batch, err := kind.shape(b.Body, b.ContentEncoding, appshape.Sender{Name: b.MachineName, ID: b.MachineID,
		Admits: func(service string) bool { return f.names.admit(b.MachineID, service, now) }}, now)
	if err != nil {
		log.Warn("机器上的应用送来的一批读不懂，不收", "machine", b.MachineName, "kind", kind.name, "bytes", len(b.Body))
		return nil, agentproto.OutcomeRefused
	}
	keep, undo, later := kind.quota.Admit(b.MachineID, b.MachineName, batch.Items(), now)
	if later {
		return nil, agentproto.OutcomeLater
	}
	if !anyTrue(keep) {
		return nil, agentproto.OutcomeStored
	}
	if b.Body, err = batch.Encode(keep); err != nil {
		undo()
		return nil, agentproto.OutcomeRefused
	}
	b.ContentEncoding = ""
	return undo, ""
}

func anyTrue(list []bool) bool {
	for _, yes := range list {
		if yes {
			return true
		}
	}
	return false
}

// MachineAppDrops 最近一小时里各台机器上的应用有多少超过上限、没有收
func (f *Forwarder) MachineAppDrops() []machine.AppDrop {
	out := []machine.AppDrop{}
	for _, signal := range []string{agentproto.SignalAppTraces, agentproto.SignalAppMetrics, agentproto.SignalAppLogs} {
		kind := f.apps[signal]
		for _, d := range kind.quota.Drops(time.Now()) {
			out = append(out, machine.AppDrop{Machine: d.Machine, Kind: kind.name, Items: d.Count, Bytes: d.Bytes, LastAt: d.LastAt})
		}
	}
	return out
}
