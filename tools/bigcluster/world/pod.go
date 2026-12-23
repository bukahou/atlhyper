package world

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func (o *workload) labels() map[string]string {
	return map[string]string{
		"app.kubernetes.io/name": o.name, "app.kubernetes.io/instance": o.name, "app.kubernetes.io/part-of": o.namespace,
		"app.kubernetes.io/managed-by": "Helm", "app.kubernetes.io/version": fmt.Sprintf("1.%d.0", o.index%40), "helm.sh/chart": "service-2.14.1", "team": o.namespace,
	}
}

func (o *workload) selector() map[string]string {
	return map[string]string{"app.kubernetes.io/name": o.name, "app.kubernetes.io/instance": o.name}
}

func (o *workload) image() string {
	return fmt.Sprintf("registry.example.com/platform/%s:1.%d.0-%s", o.name, o.index%40, hexOf(7, 45, o.index))
}

// template Pod 模板：工作负载、旧 ReplicaSet 与 Pod 共用
func (o *workload) template() corev1.PodTemplateSpec {
	labels := o.labels()
	spec := corev1.PodSpec{
		ServiceAccountName: o.name, DeprecatedServiceAccount: o.name, RestartPolicy: corev1.RestartPolicyAlways, DNSPolicy: corev1.DNSClusterFirst, SchedulerName: "default-scheduler",
		TerminationGracePeriodSeconds: ptr(int64(30)),
		SecurityContext:               &corev1.PodSecurityContext{RunAsNonRoot: ptr(true), RunAsUser: ptr(int64(10001)), FSGroup: ptr(int64(10001)), SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
		ImagePullSecrets:              []corev1.LocalObjectReference{{Name: "registry-pull"}},
		Containers:                    []corev1.Container{o.appContainer()},
		Volumes: []corev1.Volume{
			{Name: "config", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: o.name + "-config"}, DefaultMode: ptr(int32(420))}}},
			{Name: "tmp", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
		},
		Affinity: &corev1.Affinity{PodAntiAffinity: &corev1.PodAntiAffinity{PreferredDuringSchedulingIgnoredDuringExecution: []corev1.WeightedPodAffinityTerm{{Weight: 100,
			PodAffinityTerm: corev1.PodAffinityTerm{LabelSelector: &metav1.LabelSelector{MatchLabels: o.selector()}, TopologyKey: "kubernetes.io/hostname"}}}}},
		TopologySpreadConstraints: []corev1.TopologySpreadConstraint{{MaxSkew: 1, TopologyKey: "topology.kubernetes.io/zone", WhenUnsatisfiable: corev1.ScheduleAnyway, LabelSelector: &metav1.LabelSelector{MatchLabels: o.selector()}}},
	}
	if o.sidecar {
		spec.Containers = append(spec.Containers, o.proxyContainer())
	}
	return corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: map[string]string{
		"checksum/config": hexOf(64, 44, o.index), "prometheus.io/scrape": "true", "prometheus.io/port": "9090", "prometheus.io/path": "/metrics",
		"kubectl.kubernetes.io/restartedAt": "2026-11-02T03:04:05Z",
	}}, Spec: spec}
}

func (o *workload) appContainer() corev1.Container {
	env := []corev1.EnvVar{
		{Name: "POD_NAME", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{APIVersion: "v1", FieldPath: "metadata.name"}}},
		{Name: "POD_NAMESPACE", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{APIVersion: "v1", FieldPath: "metadata.namespace"}}},
		{Name: "DATABASE_PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: o.name + "-secret"}, Key: "password"}}},
		{Name: "OTEL_EXPORTER_OTLP_ENDPOINT", Value: "http://otel-collector.observability.svc.cluster.local:4317"},
		{Name: "OTEL_RESOURCE_ATTRIBUTES", Value: "service.namespace=" + o.namespace + ",deployment.environment.name=prod"},
	}
	for _, name := range []string{"LOG_LEVEL", "HTTP_PORT", "CACHE_HOST", "CACHE_PORT", "DATABASE_HOST", "DATABASE_NAME", "QUEUE_URL", "FEATURE_FLAGS", "REQUEST_TIMEOUT", "REGION"} {
		env = append(env, corev1.EnvVar{Name: name, Value: "value-of-" + name + "-for-" + o.name})
	}
	probe := func(path string) *corev1.Probe {
		return &corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: path, Port: intstr.FromString("http"), Scheme: corev1.URISchemeHTTP}}, InitialDelaySeconds: 5, TimeoutSeconds: 3, PeriodSeconds: 10, SuccessThreshold: 1, FailureThreshold: 3}
	}
	return corev1.Container{
		Name: "app", Image: o.image(), ImagePullPolicy: corev1.PullIfNotPresent, Env: env, Args: []string{"serve", "--config=/etc/app/config.yaml"},
		Ports:     []corev1.ContainerPort{{Name: "http", ContainerPort: 18973, Protocol: corev1.ProtocolTCP}, {Name: "metrics", ContainerPort: 9090, Protocol: corev1.ProtocolTCP}},
		Resources: corev1.ResourceRequirements{Requests: quantities("100m", "256Mi"), Limits: quantities("1", "512Mi")},
		VolumeMounts: []corev1.VolumeMount{{Name: "config", MountPath: "/etc/app", ReadOnly: true}, {Name: "tmp", MountPath: "/tmp"},
			{Name: "kube-api-access", MountPath: "/var/run/secrets/kubernetes.io/serviceaccount", ReadOnly: true}},
		LivenessProbe: probe("/healthz"), ReadinessProbe: probe("/readyz"), StartupProbe: probe("/healthz"), TerminationMessagePath: "/dev/termination-log", TerminationMessagePolicy: corev1.TerminationMessageReadFile,
		SecurityContext: &corev1.SecurityContext{AllowPrivilegeEscalation: ptr(false), ReadOnlyRootFilesystem: ptr(true), Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}},
	}
}

func (o *workload) proxyContainer() corev1.Container {
	return corev1.Container{
		Name: "proxy", Image: "registry.example.com/mesh/proxy:2.4.1", ImagePullPolicy: corev1.PullIfNotPresent,
		Env:   []corev1.EnvVar{{Name: "UPSTREAM", Value: "127.0.0.1:8080"}, {Name: "LOG_LEVEL", Value: "warn"}, {Name: "ADMIN_PORT", Value: "15000"}},
		Ports: []corev1.ContainerPort{{Name: "proxy", ContainerPort: 15001, Protocol: corev1.ProtocolTCP}}, Resources: corev1.ResourceRequirements{Requests: quantities("50m", "64Mi"), Limits: quantities("500m", "128Mi")},
		VolumeMounts:           []corev1.VolumeMount{{Name: "kube-api-access", MountPath: "/var/run/secrets/kubernetes.io/serviceaccount", ReadOnly: true}},
		TerminationMessagePath: "/dev/termination-log", TerminationMessagePolicy: corev1.TerminationMessageReadFile,
	}
}

func quantities(cpu, memory string) corev1.ResourceList {
	return corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu), corev1.ResourceMemory: resource.MustParse(memory)}
}

// PodCount 现在有几个 Pod
func (w *World) PodCount() int { return len(w.pods) }

func (w *World) slot(i int) podSlot {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.pods[i]
}

func (s podSlot) name() string {
	switch s.owner.kind {
	case "StatefulSet":
		return fmt.Sprintf("%s-%d", s.owner.name, s.ordinal)
	case "DaemonSet":
		return s.owner.name + "-" + hexOf(5, 40, s.owner.index, s.ordinal, s.generation)
	default:
		return replicaSetName(s.owner, 0) + "-" + hexOf(5, 41, s.owner.index, s.ordinal, s.generation)
	}
}

// Pod 第 i 个 Pod
func (w *World) Pod(i int) *corev1.Pod {
	s := w.slot(i)
	o := s.owner
	t := o.template()
	ownerKind, ownerName := o.kind, o.name
	if o.kind == "Deployment" {
		ownerKind, ownerName = "ReplicaSet", replicaSetName(o, 0)
		t.Labels["pod-template-hash"] = templateHash(o, 0)
	}
	p := &corev1.Pod{ObjectMeta: t.ObjectMeta, Spec: t.Spec}
	p.Name, p.Namespace, p.UID, p.ResourceVersion = s.name(), o.namespace, types.UID(uid(1, i, s.generation)), fmt.Sprint(100000+i)
	p.GenerateName, p.CreationTimestamp = ownerName+"-", metav1.NewTime(s.createdAt)
	p.OwnerReferences = []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: ownerKind, Name: ownerName, UID: types.UID(uid(2, o.index, 0)), Controller: ptr(true), BlockOwnerDeletion: ptr(true)}}
	p.Spec.NodeName, p.Spec.PreemptionPolicy, p.Spec.Priority, p.Spec.EnableServiceLinks = NodeName(s.node), ptr(corev1.PreemptLowerPriority), ptr(int32(0)), ptr(true)
	p.Spec.Tolerations = []corev1.Toleration{
		{Key: "node.kubernetes.io/not-ready", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoExecute, TolerationSeconds: ptr(int64(300))},
		{Key: "node.kubernetes.io/unreachable", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoExecute, TolerationSeconds: ptr(int64(300))}}
	p.Spec.Volumes = append(p.Spec.Volumes, corev1.Volume{Name: "kube-api-access", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{DefaultMode: ptr(int32(420)), Sources: []corev1.VolumeProjection{
		{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{ExpirationSeconds: ptr(int64(3607)), Path: "token"}},
		{ConfigMap: &corev1.ConfigMapProjection{LocalObjectReference: corev1.LocalObjectReference{Name: "kube-root-ca.crt"}, Items: []corev1.KeyToPath{{Key: "ca.crt", Path: "ca.crt"}}}},
		{DownwardAPI: &corev1.DownwardAPIProjection{Items: []corev1.DownwardAPIVolumeFile{{Path: "namespace", FieldRef: &corev1.ObjectFieldSelector{APIVersion: "v1", FieldPath: "metadata.namespace"}}}}}}}}})
	p.Status = podStatus(p, s)
	p.ManagedFields = []metav1.ManagedFieldsEntry{
		{Manager: "kube-controller-manager", Operation: metav1.ManagedFieldsOperationUpdate, APIVersion: "v1", Time: &p.CreationTimestamp, FieldsType: "FieldsV1", FieldsV1: w.fieldsOf("pod/"+o.namespace+"/"+o.name, map[string]any{"metadata": map[string]any{"annotations": p.Annotations, "labels": p.Labels, "generateName": "", "ownerReferences": map[string]any{}}, "spec": t.Spec})},
		{Manager: "kubelet", Operation: metav1.ManagedFieldsOperationUpdate, APIVersion: "v1", Subresource: "status", Time: &p.CreationTimestamp, FieldsType: "FieldsV1", FieldsV1: w.fieldsOf("podstatus", map[string]any{"status": p.Status})},
	}
	return p
}

func podStatus(p *corev1.Pod, s podSlot) corev1.PodStatus {
	started := metav1.NewTime(s.createdAt.Add(8 * time.Second))
	ip := fmt.Sprintf("127.%d.%d.%d", 16+s.node/250, s.node%250, 2+(s.ordinal*13+s.owner.index)%250)
	st := corev1.PodStatus{Phase: corev1.PodRunning, HostIP: nodeIP(s.node), HostIPs: []corev1.HostIP{{IP: nodeIP(s.node)}}, PodIP: ip, PodIPs: []corev1.PodIP{{IP: ip}}, StartTime: &p.CreationTimestamp, QOSClass: corev1.PodQOSBurstable}
	for _, c := range []corev1.PodConditionType{"PodReadyToStartContainers", corev1.PodInitialized, corev1.PodReady, corev1.ContainersReady, corev1.PodScheduled} {
		st.Conditions = append(st.Conditions, corev1.PodCondition{Type: c, Status: corev1.ConditionTrue, LastTransitionTime: started})
	}
	for _, c := range p.Spec.Containers {
		st.ContainerStatuses = append(st.ContainerStatuses, corev1.ContainerStatus{Name: c.Name, Ready: true, Started: ptr(true), Image: c.Image, RestartCount: int32(s.owner.index % 3),
			ImageID:     "registry.example.com/platform/" + s.owner.name + "@sha256:" + hexOf(64, 42, s.owner.index),
			ContainerID: "containerd://" + hexOf(64, 43, s.owner.index, s.ordinal, s.generation, len(c.Name)), State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: started}}})
	}
	return st
}

func ptr[T any](v T) *T { return &v }
