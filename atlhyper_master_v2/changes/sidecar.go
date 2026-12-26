package changes

import (
	"slices"
	"sort"

	"AtlHyper/model_v3/cluster"
)

// sidecar（cluster.PodTemplate.Sidecars）换镜像、改资源、改别的、加减一个，也是一次发布；详情里写明改到的是哪几个，
// 「发布到哪一版」仍只看主容器。旧版 Agent 不带这一项：两份快照都带时才比，
// 免得 Station 升级后第一份把每个带 sidecar 的工作负载都记成一次发布

// DetailSidecars 发布的详情里：改到的 sidecar（容器名，按名字排）
const DetailSidecars = "sidecars"

// newSidecarStates 模板里各 sidecar 的状态（容器名 → 状态）；旧版 Agent 不带时为 nil（不知道，不是没有）
func newSidecarStates(tpl cluster.PodTemplate) map[string]workloadState {
	if tpl.Sidecars == nil {
		return nil
	}
	out := make(map[string]workloadState, len(tpl.Sidecars))
	for _, c := range tpl.Sidecars {
		out[c.Name] = newWorkloadState(0, false, cluster.PodTemplate{Containers: []cluster.ContainerDetail{c}})
	}
	return out
}

// sidecarsChanged 两份之间改到的 sidecar（按名字排）；有一份不知道时为空
func sidecarsChanged(before, now map[string]workloadState) []string {
	if before == nil || now == nil {
		return nil
	}
	var names []string
	for name, n := range now {
		if b, ok := before[name]; !ok || b.template != n.template || b.envFrom != n.envFrom {
			names = append(names, name)
		}
	}
	for name := range before {
		if _, ok := now[name]; !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// addSidecarDetail 改到的 sidecar 改了什么，并进发布的详情（主容器的在前）
func addSidecarDetail(detail map[string]any, before, now map[string]workloadState, names []string) {
	if len(names) == 0 {
		return
	}
	detail[DetailSidecars] = names
	images, _ := detail["images"].([]imageChange)
	parts, _ := detail["parts"].([]string)
	env, hasEnv := detail["envCount"].(intChange)
	for _, name := range names {
		b, had := before[name]
		n, has := now[name]
		if !had || !has { // 加了一个、减了一个
			parts = append(parts, PartContainers)
			continue
		}
		d := rolloutDetail(b, n, b.envFrom != n.envFrom)
		if more, ok := d["images"].([]imageChange); ok {
			images = append(images, more...)
		}
		if more, ok := d["parts"].([]string); ok {
			parts = append(parts, more...)
		}
		if more, ok := d["envCount"].(intChange); ok {
			env, hasEnv = intChange{env.From + more.From, env.To + more.To}, true
		}
		for _, flag := range []string{"resourcesChanged", "envChanged"} {
			if d[flag] != nil {
				detail[flag] = d[flag]
			}
		}
	}
	if len(images) > 0 {
		detail["images"] = images
	}
	if len(parts) > 0 {
		sort.Strings(parts)
		detail["parts"] = slices.Compact(parts)
	}
	if hasEnv {
		detail["envCount"] = env
	}
}

// missedSidecarImages 主控停着时各 sidecar 换过的镜像（相邻两个历史版本之间，按名字排）；有一边不带时比不出来，为空
func missedSidecarImages(before, now map[string]string) []imageChange {
	var out []imageChange
	for name, to := range now {
		if from := before[name]; from != "" && to != "" && from != to {
			out = append(out, imageChange{Container: name, From: from, To: to})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Container < out[j].Container })
	return out
}

func containersOf(images []imageChange) []string {
	names := make([]string, len(images))
	for i, img := range images {
		names[i] = img.Container
	}
	return names
}
