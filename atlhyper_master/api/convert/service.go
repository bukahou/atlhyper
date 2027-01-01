// atlhyper_master_v2/model/convert/service.go
// cluster.Service → model.ServiceItem / model.ServiceDetail 转换函数
package convert

import (
	"fmt"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// ServiceItem 转换为列表项（扁平）
func ServiceItem(src *cluster.Service) model.ServiceItem {
	return model.ServiceItem{
		Name:      src.Summary.Name,
		Namespace: src.Summary.Namespace,
		Type:      src.Summary.Type,
		ClusterIP: src.Summary.ClusterIP,
		Ports:     formatServicePorts(src.Ports),
		Protocol:  firstProtocol(src.Ports),
		Selector:  formatSelector(src.Selector),
		CreatedAt: src.Summary.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		Pods:      ServicePods(src.Backends),
		Status:    ServiceStatus(src),
	}
}

// ServicePods Service 后面有几个 Pod、几个就绪（取自 EndpointSlice；没有后端信息时为 nil）。资源清单与服务列表共用
func ServicePods(b *cluster.ServiceBackends) *model.ServicePods {
	if b == nil {
		return nil
	}
	return &model.ServicePods{Ready: b.Summary.Ready, Total: b.Summary.Total}
}

// ServiceItems 转换多个 Service 为列表项
func ServiceItems(src []cluster.Service) []model.ServiceItem {
	if src == nil {
		return []model.ServiceItem{}
	}
	result := make([]model.ServiceItem, len(src))
	for i := range src {
		result[i] = ServiceItem(&src[i])
	}
	return result
}

// formatServicePorts 格式化端口为字符串，如 "80:30080/TCP→8080, 443/TCP→8443"
func formatServicePorts(ports []cluster.ServicePort) string {
	if len(ports) == 0 {
		return ""
	}
	parts := make([]string, len(ports))
	for i, p := range ports {
		s := fmt.Sprintf("%d", p.Port)
		if p.NodePort > 0 {
			s = fmt.Sprintf("%d:%d", p.Port, p.NodePort)
		}
		s += "/" + p.Protocol
		if p.TargetPort != "" && p.TargetPort != fmt.Sprintf("%d", p.Port) {
			s += "→" + p.TargetPort
		}
		parts[i] = s
	}
	return strings.Join(parts, ", ")
}

// firstProtocol 获取第一个端口的协议
func firstProtocol(ports []cluster.ServicePort) string {
	if len(ports) == 0 {
		return ""
	}
	return ports[0].Protocol
}

// formatSelector 格式化 selector 为字符串，如 "app=nginx,tier=frontend"
func formatSelector(sel map[string]string) string {
	if len(sel) == 0 {
		return ""
	}
	keys := make([]string, 0, len(sel))
	for k := range sel {
		keys = append(keys, k)
	}
	sort.Strings(keys) // 顺序固定：map 遍历顺序不定，同一个选择器每次写出来要一样
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+sel[k])
	}
	return strings.Join(parts, ",")
}
