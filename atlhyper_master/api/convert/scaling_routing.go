package convert

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// HPAItem 转换 HPA 为列表项
func HPAItem(src *cluster.HorizontalPodAutoscaler) model.HPAItem {
	metrics := make([]model.HPAMetricItem, 0, len(src.Metrics))
	for _, m := range src.Metrics {
		metrics = append(metrics, model.HPAMetricItem{Name: m.Name, Target: m.Target})
	}
	return model.HPAItem{
		Name: src.Name, Namespace: src.Namespace, Target: src.TargetKind + "/" + src.TargetName,
		MinReplicas: src.MinReplicas, MaxReplicas: src.MaxReplicas, CurrentReplicas: src.CurrentReplicas, DesiredReplicas: src.DesiredReplicas,
		Metrics: metrics, LastScaleTime: formatTimePtr(src.LastScaleTime),
	}
}

// HPAItems 转换多个 HPA 为列表项
func HPAItems(src []cluster.HorizontalPodAutoscaler) []model.HPAItem {
	result := make([]model.HPAItem, len(src))
	for i := range src {
		result[i] = HPAItem(&src[i])
	}
	return result
}

// HTTPRouteItem 转换 HTTPRoute 为列表项
func HTTPRouteItem(src *cluster.HTTPRoute) model.HTTPRouteItem {
	return model.HTTPRouteItem{
		Name: src.Name, Namespace: src.Namespace,
		Hostnames: nonNilStrings(src.Hostnames), Parents: nonNilStrings(src.Parents), Backends: nonNilStrings(src.Backends),
		Rules: src.Rules, Accepted: src.Accepted, CreatedAt: formatTimePtr(&src.CreatedAt), Age: formatAge(src.CreatedAt),
	}
}

// HTTPRouteItems 转换多个 HTTPRoute 为列表项
func HTTPRouteItems(src []cluster.HTTPRoute) []model.HTTPRouteItem {
	result := make([]model.HTTPRouteItem, len(src))
	for i := range src {
		result[i] = HTTPRouteItem(&src[i])
	}
	return result
}

// GatewayItem 转换 Gateway 为列表项
func GatewayItem(src *cluster.Gateway) model.GatewayItem {
	out := model.GatewayItem{
		Name: src.Name, Namespace: src.Namespace, ClassName: src.ClassName,
		Listeners: make([]model.GatewayListenerItem, 0, len(src.Listeners)), Hostnames: []string{}, Certificates: []string{},
		AttachedRoutes: src.AttachedRoutes, Ready: src.Ready, CreatedAt: formatTimePtr(&src.CreatedAt), Age: formatAge(src.CreatedAt),
	}
	seenHost, seenCert := map[string]bool{}, map[string]bool{}
	for _, l := range src.Listeners {
		out.Listeners = append(out.Listeners, model.GatewayListenerItem{Name: l.Name, Port: l.Port, Protocol: l.Protocol, Hostname: l.Hostname,
			Certificates: nonNilStrings(l.Certificates), AttachedRoutes: l.AttachedRoutes})
		if l.Hostname != "" && !seenHost[l.Hostname] {
			seenHost[l.Hostname] = true
			out.Hostnames = append(out.Hostnames, l.Hostname)
		}
		for _, c := range l.Certificates {
			if !seenCert[c] {
				seenCert[c] = true
				out.Certificates = append(out.Certificates, c)
			}
		}
	}
	switch {
	case src.Ready == nil:
	case *src.Ready:
		out.Tone = string(model.ToneOK)
	default:
		out.Tone = string(model.ToneWarn)
	}
	return out
}

// GatewayItems 转换多个 Gateway 为列表项
func GatewayItems(src []cluster.Gateway) []model.GatewayItem {
	result := make([]model.GatewayItem, len(src))
	for i := range src {
		result[i] = GatewayItem(&src[i])
	}
	return result
}
