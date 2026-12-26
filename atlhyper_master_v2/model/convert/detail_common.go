package convert

import (
	"sort"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// 资源抽屉详情共用的转换：容器、资源量、健康检查、Pod 列表、更新方式

// detailResources requests / limits 里的 cpu 与 memory；没写或读不懂的为 nil
func detailResources(m map[string]string) model.DetailResources {
	var out model.DetailResources
	if q, err := resource.ParseQuantity(m["cpu"]); err == nil && m["cpu"] != "" {
		v := q.AsApproximateFloat64()
		out.CPUCores = &v
	}
	if q, err := resource.ParseQuantity(m["memory"]); err == nil && m["memory"] != "" {
		v := q.Value()
		out.MemoryBytes = &v
	}
	return out
}

func detailProbe(p *cluster.Probe) *model.DetailProbe {
	if p == nil {
		return nil
	}
	return &model.DetailProbe{Type: probeType(p.Type), Path: p.Path, Port: p.Port, Command: p.Command, PeriodSeconds: p.PeriodSeconds, FailureThreshold: p.FailureThreshold}
}

// probeType Agent 交来的探针方式（httpGet / tcpSocket / exec / grpc）→ 代码 http / tcp / exec / grpc
func probeType(t string) string {
	switch strings.ToLower(t) {
	case "httpget", "http":
		return "http"
	case "tcpsocket", "tcp":
		return "tcp"
	case "grpc":
		return "grpc"
	}
	return "exec"
}

func detailPorts(ports []cluster.ContainerPort) []model.DetailPort {
	out := make([]model.DetailPort, 0, len(ports))
	for _, p := range ports {
		proto := p.Protocol
		if proto == "" {
			proto = "TCP"
		}
		out = append(out, model.DetailPort{Name: p.Name, Port: p.ContainerPort, Protocol: proto})
	}
	return out
}

// detailContainers 模板里的容器（主容器在前、sidecar 在后）
func detailContainers(tpl *cluster.PodTemplate) []model.DetailContainer {
	cs := tpl.LongRunning()
	out := make([]model.DetailContainer, 0, len(cs))
	for i := range cs {
		c := &cs[i]
		out = append(out, model.DetailContainer{
			Name: c.Name, Image: c.Image, Sidecar: i >= len(tpl.Containers), Requests: detailResources(c.Requests), Limits: detailResources(c.Limits),
			Ports: detailPorts(c.Ports), Readiness: detailProbe(c.ReadinessProbe), Liveness: detailProbe(c.LivenessProbe),
		})
	}
	return out
}

// detailPods 工作负载下面的 Pod：不正常的在前（出错 → 有问题 → 其余），同档重启多的在前，再按名字
func detailPods(pods []*cluster.Pod) []model.DetailPod {
	out := make([]model.DetailPod, 0, len(pods))
	for _, p := range pods {
		out = append(out, model.DetailPod{
			Name: p.Summary.Name, Namespace: p.Summary.Namespace, Node: p.Summary.NodeName,
			StatusLevel: PodStatusLevel(p), StatusReason: failingContainerReason(p), Ready: p.IsReady(),
			Restarts: p.Status.Restarts, CreatedAt: p.Summary.CreatedAt.UTC().Format(timeFormat),
		})
	}
	rank := func(l model.StatusLevel) int {
		switch l {
		case model.StatusError:
			return 0
		case model.StatusWarning:
			return 1
		}
		return 2
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ri, rj := rank(out[i].StatusLevel), rank(out[j].StatusLevel); ri != rj {
			return ri < rj
		}
		if out[i].Restarts != out[j].Restarts {
			return out[i].Restarts > out[j].Restarts
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// strategyType K8s 的更新方式 → 代码
func strategyType(t string) string {
	switch t {
	case "RollingUpdate":
		return "rolling_update"
	case "Recreate":
		return "recreate"
	case "OnDelete":
		return "on_delete"
	}
	return strings.ToLower(t)
}

func detailStrategy(u *cluster.UpdateStrategy) model.DetailStrategy {
	if u == nil {
		return model.DetailStrategy{Type: "rolling_update"}
	}
	return model.DetailStrategy{Type: strategyType(u.Type), MaxUnavailable: u.MaxUnavailable, MaxSurge: u.MaxSurge, Partition: u.Partition}
}

func stampPtr(t *time.Time) *string {
	if t == nil || t.IsZero() {
		return nil
	}
	s := t.UTC().Format(timeFormat)
	return &s
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timeFormat)
}
