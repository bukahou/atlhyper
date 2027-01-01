package envcheck

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// nodes 机器的指标：每台 Linux 的机器都该有
func (c *check) nodes() {
	if c.cannotTell(model.EnvironmentNodeMetrics) {
		return
	}
	var got []string
	if c.otel != nil {
		for i := range c.otel.MetricsNodes {
			got = append(got, c.otel.MetricsNodes[i].NodeName)
		}
	}
	want := nodeNames(c.Snapshot, nodeLinux)
	missing := slices.DeleteFunc(slices.Clone(want), func(n string) bool { return slices.Contains(got, n) })
	arrived := len(want) - len(missing)
	switch {
	case len(want) == 0: // 一台机器都没读到：上面 K8s 那一行会说
	case len(missing) == 0:
		c.fine(model.EnvironmentNodeMetrics, say(model.EnvNodesOK, "got", arrived, "total", len(want)))
	case arrived == 0:
		c.attention(item(model.EnvironmentNodeMetrics, model.ToneWarn, say(model.EnvStateMissing), say(model.EnvNodesNone),
			link(model.EnvironmentLinkTrouble), model.EnvNodesMissing))
	default:
		c.attention(item(model.EnvironmentNodeMetrics, model.ToneWarn, say(model.EnvStatePartly, "got", arrived, "total", len(want)),
			say(model.EnvNodesPartly, "nodes", firstFew(missing), "count", len(missing)), link(model.EnvironmentLinkTrouble), model.EnvNodesMissing))
	}
}

const metricsServerGroup = "metrics.k8s.io"

// containers 容器现在的用量：来自 metrics-server
func (c *check) containers() {
	running, got := 0, 0
	for i := range c.Snapshot.Pods {
		s := &c.Snapshot.Pods[i].Status
		if s.Phase != "Running" {
			continue
		}
		running++
		if s.CPUUsage != "" || s.MemoryUsage != "" {
			got++
		}
	}
	switch {
	case running == 0:
	case got > 0:
		c.fine(model.EnvironmentContainerUsage, say(model.EnvUsageOK, "got", got, "total", running))
	case c.env == nil, slices.Contains(c.env.Unread, cluster.EnvironmentAPIGroups):
		c.unknown(model.EnvironmentContainerUsage, say(model.EnvUsageUnread))
	case slices.Contains(c.env.APIGroups, metricsServerGroup):
		c.attention(item(model.EnvironmentContainerUsage, model.ToneWarn, say(model.EnvStateMissing), say(model.EnvUsageEmpty),
			link(model.EnvironmentLinkMetricsServer), model.EnvUsageMissing))
	default:
		c.todo(item(model.EnvironmentContainerUsage, model.ToneWarn, say(model.EnvStateMissing), say(model.EnvUsageNoServer),
			link(model.EnvironmentLinkMetricsServer), model.EnvUsageMissing))
	}
}

// volumes 卷用了多少，只写一行。K8s 不报机器目录做的卷；机器自己盘上的（k3s 自带的本地存储就是）报的是整块盘的用量 ——
// 这两种都要看那台机器的磁盘，不算「有」；一个报自己用量的都没有时整行归在「没有」里
func (c *check) volumes() {
	if c.reach != reachOK || c.otel == nil {
		return
	}
	kinds := map[string]string{} // 卷名 → 哪一种
	for i := range c.Snapshot.PersistentVolumes {
		kinds[c.Snapshot.PersistentVolumes[i].Name] = c.Snapshot.PersistentVolumes[i].VolumeSourceType
	}
	whole := c.Snapshot.WholeDiskVolumes()
	disk, dir, got, reported := len(whole), 0, 0, map[string]bool{}
	for _, v := range c.otel.VolumesNow {
		key := v.Namespace + "/" + v.PVC
		reported[key] = true
		if _, ok := whole[key]; !ok {
			got++
		}
	}
	for i := range c.Snapshot.PersistentVolumeClaims {
		if pvc := &c.Snapshot.PersistentVolumeClaims[i]; kinds[pvc.VolumeName] == "HostPath" && !reported[pvc.Namespace+"/"+pvc.Name] {
			dir++
		}
	}
	machine := disk + dir
	total := max(len(c.Snapshot.PersistentVolumeClaims), got+machine) // 报了用量、清单里却还没有的（刚建的）也算一个
	switch {
	case got > 0 && machine > 0:
		c.fine(model.EnvironmentVolumes, say(model.EnvVolumesMixed, "got", got, "total", total, "machine", machine))
	case got > 0 && got == total:
		c.fine(model.EnvironmentVolumes, say(model.EnvVolumesOK, "count", got))
	case got > 0:
		c.fine(model.EnvironmentVolumes, say(model.EnvVolumesSome, "got", got, "total", total))
	case disk > 0 && dir > 0:
		c.none(model.EnvironmentVolumes, say(model.EnvVolumesMachine, "count", machine))
	case disk > 0:
		c.none(model.EnvironmentVolumes, say(model.EnvVolumesDisk, "count", disk))
	case dir > 0:
		c.none(model.EnvironmentVolumes, say(model.EnvVolumesHost, "count", dir))
	}
}
