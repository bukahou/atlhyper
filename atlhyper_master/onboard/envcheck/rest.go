package envcheck

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
	"AtlHyper/model/metrics"
)

// k8s 集群的状态：快照本身就是它；有几类没采到时说是哪几类
func (c *check) k8s() {
	if c.Online {
		c.fine(model.EnvironmentK8s, say(model.EnvK8sOK, "seconds", max(signalOf(c.Freshness, "k8s").LagSeconds, 0)))
	}
	var kinds []string
	for _, k := range c.Snapshot.StaleKinds {
		if k.Unavailable && !slices.Contains(kinds, k.Kind) {
			kinds = append(kinds, k.Kind)
		}
	}
	if len(kinds) > 0 {
		slices.Sort(kinds)
		c.attention(item(model.EnvironmentK8s, model.ToneWarn, say(model.EnvStateNotReadIt), say(model.EnvK8sUnread, "kinds", firstFew(kinds)),
			link(model.EnvironmentLinkTrouble), ""))
	}
}

// telemetry 收数据的那一层没有装、或断了：下面几样都不用再各说一遍
func (c *check) telemetry() {
	switch c.reach {
	case reachNone:
		c.attention(item(model.EnvironmentTelemetry, model.ToneWarn, say(model.EnvStateOff), say(model.EnvTelemetryNone), link(model.EnvironmentLinkUpgrade), ""))
	case reachDown:
		why := say(model.EnvTelemetryStore) // 不知道最后一条在什么时候：存数据的库还没起来，或查不了
		if at := signalOf(c.Freshness, "metrics").LastDataAt; at != "" {
			why = say(model.EnvTelemetryDown, "at", at)
		}
		c.attention(item(model.EnvironmentTelemetry, model.ToneWarn, say(model.EnvStateStopped), why, link(model.EnvironmentLinkTrouble), ""))
	}
}

// probes 从外面探测：有没有结果；从集群里面打不开的几个域名要人看一眼
func (c *check) probes() {
	switch {
	case c.Snapshot.ProbeExport == cluster.ProbeExportNone:
		if c.reach != reachNone { // 没有装收数据的那一层时本来就没有地方发
			c.attention(item(model.EnvironmentProbes, model.ToneWarn, say(model.EnvStateOff), say(model.EnvProbesNoExport), link(model.EnvironmentLinkTrouble), ""))
		}
		return
	case !c.HostsKnown && len(c.Snapshot.EntryRoutes()) > 0:
		c.unknown(model.EnvironmentProbes, say(model.EnvProbesUnread))
		return
	}
	known := 0
	var blocked []string
	for i := range c.Hosts {
		h := &c.Hosts[i]
		if h.Known {
			known++
		}
		if h.InsideBlocked {
			blocked = append(blocked, h.Host)
		}
	}
	switch {
	case known > 0:
		c.fine(model.EnvironmentProbes, say(model.EnvProbesOK, "count", known))
	case len(c.Snapshot.EntryRoutes()) == 0:
		c.none(model.EnvironmentProbes, say(model.EnvProbesNone))
	default:
		c.unknown(model.EnvironmentProbes, say(model.EnvProbesUnread))
	}
	if len(blocked) > 0 {
		slices.Sort(blocked)
		it := item(model.EnvironmentInsideBlocked, model.ToneWarn, say(model.EnvStateLook), say(model.EnvInsideWhy, "count", len(blocked)),
			&model.EnvironmentHow{Kind: model.EnvironmentHowConfirm, Hosts: blocked}, "")
		it.About = map[string]any{"count": len(blocked)}
		c.attention(it)
	}
}

// drops 网络层丢的包：只有 Cilium 给得出。这一轮没查到、也没有上一份时说不出收没收到，照实说没查到
func (c *check) drops() {
	if c.reach != reachOK || c.otel == nil {
		return
	}
	if d := c.otel.PacketDrops; d != nil && len(d.Nodes) > 0 {
		c.fine(model.EnvironmentDrops, say(model.EnvDropsOK))
		return
	}
	switch {
	case c.env == nil, slices.Contains(c.env.Unread, cluster.EnvironmentAPIGroups):
		c.unknown(model.EnvironmentDrops, say(model.EnvDropsUnread))
	case networkOf(c.env) == networkCilium && c.otel.Unread(cluster.OTelSignalPacketDrops):
		c.unknown(model.EnvironmentDrops, say(model.EnvDropsNotQueried))
	case networkOf(c.env) == networkCilium && c.env.Scrapes != nil && c.env.Scrapes.CiliumDrops:
		c.attention(item(model.EnvironmentDrops, model.ToneUnknown, say(model.EnvStateMissing), say(model.EnvDropsNothing), nil, model.EnvDropsMissing))
	case networkOf(c.env) == networkCilium:
		c.attention(item(model.EnvironmentDrops, model.ToneUnknown, say(model.EnvStateOff), say(model.EnvDropsOff),
			c.setting("station.collector.scrape.ciliumDrops", "true"), model.EnvDropsMissing))
	case networkOf(c.env) != "":
		c.none(model.EnvironmentDrops, say(model.EnvDropsOther, "network", networkOf(c.env)))
	default:
		c.none(model.EnvironmentDrops, say(model.EnvDropsUnknown))
	}
}

// machines 不在集群里的机器：接了几台、收了什么，几台没有声音、选了却读不了、日志没存全；一台都没有就不提。Station 不在时说不出，也不提
func (c *check) machines() {
	switch n := c.Machines; {
	case n.Total == 0 || !c.Online:
	case len(n.Silent) > 0:
		c.attention(item(model.EnvironmentMachines, model.ToneWarn, say(model.EnvStateLook),
			say(model.EnvMachinesSilent, "count", n.Total, "silent", len(n.Silent), "names", firstFew(n.Silent)), nil, ""))
	case len(n.Unread) > 0:
		c.attention(item(model.EnvironmentMachines, model.ToneWarn, say(model.EnvStateLook),
			say(model.EnvMachinesUnread, "count", n.Total, "unread", len(n.Unread), "names", firstFew(n.Unread)), nil, ""))
	case len(n.Dropped) > 0:
		c.attention(item(model.EnvironmentMachines, model.ToneWarn, say(model.EnvStateLook),
			say(model.EnvMachinesDropped, "count", n.Total, "dropped", len(n.Dropped), "names", firstFew(n.Dropped)), nil, ""))
	case n.Waiting > 0:
		c.fine(model.EnvironmentMachines, say(model.EnvMachinesWaiting, "count", n.Total, "waiting", n.Waiting, "logs", n.Logs, "docker", n.Docker))
	default:
		c.fine(model.EnvironmentMachines, say(model.EnvMachinesOK, "count", n.Total, "logs", n.Logs, "docker", n.Docker))
	}
}

// store 存监控数据的地方：占了多少，照现在的速度等不等得到开始删旧的
func (c *check) store() {
	if c.reach != reachOK || c.env == nil {
		return
	}
	u := c.env.Store
	if u == nil {
		c.unknown(model.EnvironmentStore, say(model.EnvStoreUnread))
		return
	}
	if u.DayBytes <= 0 {
		c.fine(model.EnvironmentStore, say(model.EnvStoreNew, "used", u.UsedBytes))
		return
	}
	if c.Freshness != nil && c.Freshness.EarliestReason == model.EarliestExpired {
		c.fine(model.EnvironmentStore, say(model.EnvStoreSteady, "used", u.UsedBytes))
		return
	}
	days, keep := int(u.FreeBytes/u.DayBytes), keepDays(c.otel)
	if keep > 0 && days < keep-c.storedDays() {
		c.attention(item(model.EnvironmentStore, model.ToneWarn, say(model.EnvStateFull, "days", days),
			say(model.EnvStoreFull, "used", u.UsedBytes, "free", u.FreeBytes, "days", days, "keep", keep), link(model.EnvironmentLinkTrouble), ""))
		return
	}
	c.fine(model.EnvironmentStore, say(model.EnvStoreOK, "used", u.UsedBytes, "days", days))
}

// keepDays 数据留几天；不会删的为 0
func keepDays(otel *cluster.OTelSnapshot) int {
	keep := command.TelemetryRetention
	if otel != nil && otel.Freshness != nil && otel.Freshness.EarliestRetentionSeconds != nil {
		keep = time.Duration(*otel.Freshness.EarliestRetentionSeconds) * time.Second
	}
	return int(keep / (24 * time.Hour))
}

// storedDays 已经存了几天
func (c *check) storedDays() int {
	if c.otel == nil || c.otel.Freshness == nil || c.otel.Freshness.EarliestAt.IsZero() {
		return 0
	}
	return int(max(c.Snapshot.FetchedAt.Sub(c.otel.Freshness.EarliestAt), 0) / (24 * time.Hour))
}

// station 我们自己的两样：Station，与每台机器上的 Agent
func (c *check) station() {
	if c.env == nil {
		c.attention(item(model.EnvironmentStation, model.ToneUnknown, say(model.EnvStateLook), say(model.EnvStationOld), link(model.EnvironmentLinkUpgrade), ""))
		return
	}
	switch {
	case !c.Online: // 最上面那一句说了
	case c.otel != nil && c.otel.NodeAgentsInstalled && c.reach == reachOK && len(c.otel.MetricsNodes) >= len(nodeNames(c.Snapshot, nodeLinux)):
		c.fine(model.EnvironmentStation, say(model.EnvStationOK))
	default:
		c.fine(model.EnvironmentStation, say(model.EnvStationAlone))
	}
}

// absent 这个环境里本来就没有的，与说一声的
func (c *check) absent() {
	if cluster.UsesDatastore(c.Snapshot.Nodes) {
		c.none(model.EnvironmentEtcd, say(model.EnvEtcdDatastore))
	}
	c.temperature()
	for _, k := range []struct {
		kind      nodeKind
		key, code string
	}{{nodeWindows, model.EnvironmentWindowsNodes, model.EnvWindowsWhy}, {nodeVirtual, model.EnvironmentVirtualNodes, model.EnvVirtualWhy}} {
		if nodes := nodeNames(c.Snapshot, k.kind); len(nodes) > 0 {
			c.none(k.key, say(k.code, "nodes", firstFew(nodes), "count", len(nodes)))
		}
	}
	if c.env == nil {
		return
	}
	if kinds, unknown := meshOf(c.Snapshot); len(kinds) > 0 {
		c.none(model.EnvironmentMesh, say(model.EnvMeshWhy, "kinds", kinds))
	} else if unknown {
		c.none(model.EnvironmentMesh, say(model.EnvMeshUnknown))
	}
	c.ingressRetired()
}

// temperature 有读数的机器里哪几台没有给出温度
func (c *check) temperature() {
	if c.reach != reachOK || c.otel == nil || len(c.otel.MetricsNodes) == 0 {
		return
	}
	var without []string
	for i := range c.otel.MetricsNodes {
		n := &c.otel.MetricsNodes[i]
		if n.Temperature.CPUTempC == 0 && len(n.Temperature.Sensors) == 0 && !slices.Contains(n.Unavailable, metrics.SectionTemperature) {
			without = append(without, n.NodeName)
		}
	}
	slices.Sort(without)
	switch len(without) {
	case 0:
	case len(c.otel.MetricsNodes):
		c.none(model.EnvironmentTemperature, say(model.EnvTemperatureWhy))
	default:
		c.none(model.EnvironmentTemperature, say(model.EnvTemperatureFew, "nodes", firstFew(without), "count", len(without)))
	}
}
