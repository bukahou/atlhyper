package world

import (
	"cmp"
	"fmt"
	"maps"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	metricsv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
)

// nodeIP 节点与 Pod 的地址都在 127.0.0.0/8 里：Agent 会去连 Pod 的端口，不能连到机器外面去
func nodeIP(i int) string { return fmt.Sprintf("127.0.%d.%d", i/250, 2+i%250) }

// Nodes 全部节点；每个节点带 40 个镜像的清单（kubelet 默认最多报 50 个）
func (w *World) Nodes() (out []*corev1.Node) {
	for i := range w.Size.Nodes {
		name := NodeName(i)
		labels := map[string]string{"kubernetes.io/hostname": name, "kubernetes.io/arch": "amd64", "kubernetes.io/os": "linux", "node.kubernetes.io/instance-type": "m6i.2xlarge",
			"topology.kubernetes.io/region": "region-1", "topology.kubernetes.io/zone": fmt.Sprintf("region-1%c", 'a'+i%3), "node-pool": "general"}
		n := &corev1.Node{ObjectMeta: w.meta(7, "", name, i, labels, nil)}
		n.Annotations = map[string]string{"node.alpha.kubernetes.io/ttl": "0", "volumes.kubernetes.io/controller-managed-attach-detach": "true"}
		maps.Copy(n.Annotations, w.Flavor.NodeAnnotations)
		n.Spec = corev1.NodeSpec{PodCIDR: fmt.Sprintf("127.%d.%d.0/24", 16+i/250, i%250), ProviderID: "example:///region-1a/" + name}
		size := corev1.ResourceList{}
		for k, v := range quantities("8", "32Gi") {
			size[k] = v
		}
		size[corev1.ResourcePods] = *quantityOf("110")
		n.Status = corev1.NodeStatus{Capacity: size, Allocatable: size, Addresses: []corev1.NodeAddress{{Type: corev1.NodeInternalIP, Address: nodeIP(i)}, {Type: corev1.NodeHostName, Address: name}},
			NodeInfo: corev1.NodeSystemInfo{MachineID: uid(8, i, 0), SystemUUID: uid(9, i, 0), BootID: uid(10, i, 0), KernelVersion: "6.8.0-45-generic", OSImage: "Ubuntu 24.04 LTS", ContainerRuntimeVersion: "containerd://1.7.22", KubeletVersion: cmp.Or(w.Flavor.Kubelet, "v1.33.1"), OperatingSystem: "linux", Architecture: "amd64"}}
		for _, c := range []corev1.NodeConditionType{corev1.NodeMemoryPressure, corev1.NodeDiskPressure, corev1.NodePIDPressure, corev1.NodeReady} {
			status := corev1.ConditionFalse
			if c == corev1.NodeReady {
				status = corev1.ConditionTrue
			}
			n.Status.Conditions = append(n.Status.Conditions, corev1.NodeCondition{Type: c, Status: status, Reason: "KubeletReportsStatus", Message: "kubelet is posting this condition", LastHeartbeatTime: n.CreationTimestamp, LastTransitionTime: n.CreationTimestamp})
		}
		for k := range 40 {
			o := &w.workloads[(i*40+k)%len(w.workloads)]
			n.Status.Images = append(n.Status.Images, corev1.ContainerImage{SizeBytes: int64(50+k) << 20, Names: []string{"registry.example.com/platform/" + o.name + "@sha256:" + hexOf(64, 42, o.index), o.image()}})
		}
		out = append(out, n)
	}
	return out
}

// PodMetrics metrics-server 给的各 Pod 用量
func (w *World) PodMetrics() (out []*metricsv1beta1.PodMetrics) {
	for i := range w.PodCount() {
		s := w.slot(i)
		m := &metricsv1beta1.PodMetrics{ObjectMeta: metav1.ObjectMeta{Name: s.name(), Namespace: s.owner.namespace, Labels: s.owner.labels(), CreationTimestamp: metav1.NewTime(s.createdAt)}, Timestamp: metav1.NewTime(s.createdAt), Window: metav1.Duration{Duration: 15e9}}
		m.Containers = []metricsv1beta1.ContainerMetrics{{Name: "app", Usage: quantities(fmt.Sprintf("%dn", 10000000+i*977), fmt.Sprintf("%dKi", 90000+i))}}
		if s.owner.sidecar {
			m.Containers = append(m.Containers, metricsv1beta1.ContainerMetrics{Name: "proxy", Usage: quantities("2000000n", "40000Ki")})
		}
		out = append(out, m)
	}
	return out
}

// NodeMetrics metrics-server 给的各节点用量
func (w *World) NodeMetrics() (out []*metricsv1beta1.NodeMetrics) {
	for i := range w.Size.Nodes {
		out = append(out, &metricsv1beta1.NodeMetrics{ObjectMeta: metav1.ObjectMeta{Name: NodeName(i), UID: types.UID("")}, Timestamp: metav1.NewTime(w.born), Window: metav1.Duration{Duration: 15e9}, Usage: quantities("2400m", "18Gi")})
	}
	return out
}
