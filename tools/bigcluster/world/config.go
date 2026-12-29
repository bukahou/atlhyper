package world

import (
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func quantityOf(s string) *resource.Quantity { return ptr(resource.MustParse(s)) }

// NamespaceObjects 每个命名空间一份：命名空间本身、配额、默认限额、网络策略
func (w *World) NamespaceObjects() (namespaces []*corev1.Namespace, quotas []*corev1.ResourceQuota, ranges []*corev1.LimitRange, policies []*networkingv1.NetworkPolicy) {
	for i, ns := range w.namespaces {
		n := &corev1.Namespace{ObjectMeta: w.meta(20, "", ns, i, map[string]string{"kubernetes.io/metadata.name": ns, "team": ns}, nil), Status: corev1.NamespaceStatus{Phase: corev1.NamespaceActive}}
		namespaces = append(namespaces, n)
		if i < 2 {
			continue
		}
		hard := quantities("200", "400Gi")
		quotas = append(quotas, &corev1.ResourceQuota{ObjectMeta: w.meta(21, ns, "compute", i, nil, nil), Spec: corev1.ResourceQuotaSpec{Hard: hard}, Status: corev1.ResourceQuotaStatus{Hard: hard, Used: quantities("40", "90Gi")}})
		ranges = append(ranges, &corev1.LimitRange{ObjectMeta: w.meta(22, ns, "defaults", i, nil, nil), Spec: corev1.LimitRangeSpec{Limits: []corev1.LimitRangeItem{{Type: corev1.LimitTypeContainer, Default: quantities("500m", "256Mi"), DefaultRequest: quantities("50m", "64Mi")}}}})
		policies = append(policies, &networkingv1.NetworkPolicy{ObjectMeta: w.meta(23, ns, "default-deny", i, nil, nil), Spec: networkingv1.NetworkPolicySpec{PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress: []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{{NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": ns}}}}}}}})
	}
	return namespaces, quotas, ranges, policies
}

// ConfigObjects ConfigMap（每个命名空间的根证书、每个工作负载一份约 2 KB 的配置）、Secret（每个工作负载一份口令；
// 每 10 个工作负载一个 Helm 发布，各留 3 个约 16 KB 的版本）、ServiceAccount
func (w *World) ConfigObjects() (configs []*corev1.ConfigMap, secrets []*corev1.Secret, accounts []*corev1.ServiceAccount) {
	config, release := strings.Repeat("server:\n  timeout: 30s\n", 90), []byte(hexOf(12000, 47))
	for i, ns := range w.namespaces {
		configs = append(configs, &corev1.ConfigMap{ObjectMeta: w.meta(24, ns, "kube-root-ca.crt", i, nil, nil), Data: map[string]string{"ca.crt": strings.Repeat("placeholder ", 100)}})
		accounts = append(accounts, &corev1.ServiceAccount{ObjectMeta: w.meta(25, ns, "default", i, nil, nil)})
	}
	for i := range w.workloads {
		o := &w.workloads[i]
		configs = append(configs, &corev1.ConfigMap{ObjectMeta: w.meta(26, o.namespace, o.name+"-config", i, o.labels(), nil), Data: map[string]string{"config.yaml": config}})
		accounts = append(accounts, &corev1.ServiceAccount{ObjectMeta: w.meta(27, o.namespace, o.name, i, o.labels(), nil), ImagePullSecrets: []corev1.LocalObjectReference{{Name: "registry-pull"}}})
		secrets = append(secrets, &corev1.Secret{ObjectMeta: w.meta(28, o.namespace, o.name+"-secret", i, o.labels(), nil), Type: corev1.SecretTypeOpaque, Data: map[string][]byte{"password": []byte("placeholder"), "username": []byte("placeholder")}})
		for revision := range 3 {
			if i%10 == 0 {
				secrets = append(secrets, &corev1.Secret{ObjectMeta: w.meta(29, o.namespace, fmt.Sprintf("sh.helm.release.v1.%s.v%d", o.name, revision+1), i*4+revision, map[string]string{"owner": "helm", "name": o.name}, nil), Type: "helm.sh/release.v1", Data: map[string][]byte{"release": release}})
			}
		}
	}
	return configs, secrets, accounts
}

// Traffic Service、EndpointSlice 与 Ingress（每 10 个 Service 一个域名）
func (w *World) Traffic() (services []*corev1.Service, slices []*discoveryv1.EndpointSlice, ingresses []*networkingv1.Ingress) {
	first := make([]int, len(w.workloads))
	for i, n := 0, 0; i < len(w.workloads); i++ {
		first[i] = n
		n += w.workloads[i].replicas
	}
	for i := range w.Size.Services {
		at := i % len(w.workloads)
		o, name := &w.workloads[at], w.workloads[at].name
		if i >= len(w.workloads) {
			name = fmt.Sprintf("%s-%d", name, i/len(w.workloads))
		}
		spec := corev1.ServiceSpec{Type: corev1.ServiceTypeClusterIP, ClusterIP: fmt.Sprintf("10.96.%d.%d", i/250, 1+i%250), Selector: o.selector(), SessionAffinity: corev1.ServiceAffinityNone,
			Ports: []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromString("http"), Protocol: corev1.ProtocolTCP}, {Name: "metrics", Port: 9090, TargetPort: intstr.FromString("metrics"), Protocol: corev1.ProtocolTCP}}}
		svc := &corev1.Service{ObjectMeta: w.meta(30, o.namespace, name, i, o.labels(), spec), Spec: spec}
		services = append(services, svc)
		slice := &discoveryv1.EndpointSlice{ObjectMeta: w.meta(31, o.namespace, name+"-abcde", i, map[string]string{"kubernetes.io/service-name": name}, nil), AddressType: discoveryv1.AddressTypeIPv4,
			Ports: []discoveryv1.EndpointPort{{Name: ptr("http"), Port: ptr(int32(18973)), Protocol: ptr(corev1.ProtocolTCP)}}}
		for n := range min(o.replicas, 100) {
			s := w.slot(first[at] + n)
			slice.Endpoints = append(slice.Endpoints, discoveryv1.Endpoint{Addresses: []string{fmt.Sprintf("127.%d.%d.%d", 16+s.node/250, s.node%250, 2+(s.ordinal*13+o.index)%250)}, NodeName: ptr(NodeName(s.node)),
				Conditions: discoveryv1.EndpointConditions{Ready: ptr(true), Serving: ptr(true), Terminating: ptr(false)}, TargetRef: &corev1.ObjectReference{Kind: "Pod", Namespace: o.namespace, Name: s.name(), UID: types.UID(uid(1, first[at]+n, s.generation))}})
		}
		slices = append(slices, slice)
		if class, ok := w.ingressClass(); ok && i%10 == 9 {
			route := networkingv1.IngressSpec{IngressClassName: ptr(class), Rules: []networkingv1.IngressRule{{Host: name + ".invalid", IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{Paths: []networkingv1.HTTPIngressPath{
				{Path: "/", PathType: ptr(networkingv1.PathTypePrefix), Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: name, Port: networkingv1.ServiceBackendPort{Number: 80}}}}}}}}}}
			ingresses = append(ingresses, &networkingv1.Ingress{ObjectMeta: w.meta(32, o.namespace, name, i, o.labels(), route), Spec: route})
		}
	}
	return services, slices, ingresses
}

// ingressClass Ingress 写的是哪一种；这种环境里没有对外的域名时 ok 为假
func (w *World) ingressClass() (class string, ok bool) {
	if w.Flavor.Name == "" {
		return "nginx", true
	}
	return w.Flavor.IngressClass, w.Flavor.Routes
}

// Volumes 每个 StatefulSet 的副本一块盘
func (w *World) Volumes() (volumes []*corev1.PersistentVolume, claims []*corev1.PersistentVolumeClaim) {
	for _, o := range w.byKind("StatefulSet") {
		for n := range o.replicas {
			i, claim := o.index*16+n, fmt.Sprintf("data-%s-%d", o.name, n)
			size := corev1.ResourceList{corev1.ResourceStorage: *quantityOf("20Gi")}
			pvc := &corev1.PersistentVolumeClaim{ObjectMeta: w.meta(33, o.namespace, claim, i, o.labels(), nil), Spec: corev1.PersistentVolumeClaimSpec{AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}, StorageClassName: ptr("standard"), VolumeName: "pvc-" + uid(33, i, 0), Resources: corev1.VolumeResourceRequirements{Requests: size}},
				Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound, Capacity: size}}
			claims = append(claims, pvc)
			pv := &corev1.PersistentVolume{ObjectMeta: w.meta(34, "", pvc.Spec.VolumeName, i, nil, nil), Spec: corev1.PersistentVolumeSpec{Capacity: size, AccessModes: pvc.Spec.AccessModes, StorageClassName: "standard", PersistentVolumeReclaimPolicy: corev1.PersistentVolumeReclaimDelete,
				ClaimRef: &corev1.ObjectReference{Kind: "PersistentVolumeClaim", Namespace: o.namespace, Name: claim}}, Status: corev1.PersistentVolumeStatus{Phase: corev1.VolumeBound}}
			if w.Flavor.HostPath {
				pv.Spec.HostPath = &corev1.HostPathVolumeSource{Path: "/var/lib/rancher/k3s/storage/" + pvc.Spec.VolumeName}
			}
			volumes = append(volumes, pv)
		}
	}
	return volumes, claims
}
