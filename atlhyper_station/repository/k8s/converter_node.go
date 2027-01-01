// converter_node.go Node → cluster.Node。

package k8s

import (
	"strings"
	"time"

	"AtlHyper/model/cluster"

	corev1 "k8s.io/api/core/v1"
)

// =============================================================================
// Node 转换
// =============================================================================

// ConvertNode 转换 K8s Node 到 model/cluster
func ConvertNode(k8sNode *corev1.Node) cluster.Node {
	// 解析角色
	var roles []string
	for label := range k8sNode.Labels {
		if label == "node-role.kubernetes.io/master" {
			roles = append(roles, "master")
		} else if label == "node-role.kubernetes.io/control-plane" {
			roles = append(roles, "control-plane")
		} else if label == "node-role.kubernetes.io/worker" {
			roles = append(roles, "worker")
		}
	}

	// 计算 Ready 状态
	readyStatus := "Unknown"
	for _, cond := range k8sNode.Status.Conditions {
		if cond.Type == corev1.NodeReady {
			readyStatus = string(cond.Status)
			break
		}
	}

	// 计算 Age
	age := time.Since(k8sNode.CreationTimestamp.Time)
	ageStr := formatDuration(age)

	node := cluster.Node{
		Summary: cluster.NodeSummary{
			Name:         k8sNode.Name,
			Roles:        roles,
			Ready:        readyStatus,
			Schedulable:  !k8sNode.Spec.Unschedulable,
			Age:          ageStr,
			CreationTime: k8sNode.CreationTimestamp.Time,
		},
		Spec: cluster.NodeSpec{
			PodCIDRs:      k8sNode.Spec.PodCIDRs,
			ProviderID:    k8sNode.Spec.ProviderID,
			Unschedulable: k8sNode.Spec.Unschedulable,
		},
		Capacity: cluster.NodeResources{
			CPU:              k8sNode.Status.Capacity.Cpu().String(),
			Memory:           k8sNode.Status.Capacity.Memory().String(),
			Pods:             k8sNode.Status.Capacity.Pods().String(),
			EphemeralStorage: k8sNode.Status.Capacity.StorageEphemeral().String(),
		},
		Allocatable: cluster.NodeResources{
			CPU:              k8sNode.Status.Allocatable.Cpu().String(),
			Memory:           k8sNode.Status.Allocatable.Memory().String(),
			Pods:             k8sNode.Status.Allocatable.Pods().String(),
			EphemeralStorage: k8sNode.Status.Allocatable.StorageEphemeral().String(),
		},
		Info: cluster.NodeInfo{
			OSImage:                 k8sNode.Status.NodeInfo.OSImage,
			OperatingSystem:         k8sNode.Status.NodeInfo.OperatingSystem,
			Architecture:            k8sNode.Status.NodeInfo.Architecture,
			KernelVersion:           k8sNode.Status.NodeInfo.KernelVersion,
			BootID:                  k8sNode.Status.NodeInfo.BootID,
			ContainerRuntimeVersion: k8sNode.Status.NodeInfo.ContainerRuntimeVersion,
			KubeletVersion:          k8sNode.Status.NodeInfo.KubeletVersion,
			KubeProxyVersion:        k8sNode.Status.NodeInfo.KubeProxyVersion,
		},
		Labels: k8sNode.Labels,
	}

	// 获取地址（优先使用 IPv4 地址）
	for _, addr := range k8sNode.Status.Addresses {
		switch addr.Type {
		case corev1.NodeHostName:
			node.Addresses.Hostname = addr.Address
		case corev1.NodeInternalIP:
			// 优先保留 IPv4 地址（不含冒号），只有当前为空或当前是 IPv6 时才覆盖
			if node.Addresses.InternalIP == "" || (strings.Contains(node.Addresses.InternalIP, ":") && !strings.Contains(addr.Address, ":")) {
				node.Addresses.InternalIP = addr.Address
			}
		case corev1.NodeExternalIP:
			// 同样优先保留 IPv4 地址
			if node.Addresses.ExternalIP == "" || (strings.Contains(node.Addresses.ExternalIP, ":") && !strings.Contains(addr.Address, ":")) {
				node.Addresses.ExternalIP = addr.Address
			}
		}
		node.Addresses.All = append(node.Addresses.All, cluster.NodeAddr{
			Type:    string(addr.Type),
			Address: addr.Address,
		})
	}

	// 转换 Conditions
	for _, cond := range k8sNode.Status.Conditions {
		node.Conditions = append(node.Conditions, cluster.NodeCondition{
			Type:               string(cond.Type),
			Status:             string(cond.Status),
			Reason:             cond.Reason,
			Message:            cond.Message,
			LastHeartbeatTime:  cond.LastHeartbeatTime.Time,
			LastTransitionTime: cond.LastTransitionTime.Time,
		})
	}

	// 转换 Taints
	for _, taint := range k8sNode.Spec.Taints {
		nt := cluster.NodeTaint{
			Key:    taint.Key,
			Value:  taint.Value,
			Effect: string(taint.Effect),
		}
		if taint.TimeAdded != nil {
			t := taint.TimeAdded.Time
			nt.TimeAdded = &t
		}
		node.Taints = append(node.Taints, nt)
	}

	return node
}
