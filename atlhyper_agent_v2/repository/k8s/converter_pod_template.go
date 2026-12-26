// converter_pod_template.go 工作负载共用的 Pod 模板：调度、容器规格、探针。

package k8s

import (
	"strings"

	"AtlHyper/model_v3/cluster"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// convertPodTemplate 转换 Pod 模板
func convertPodTemplate(spec *corev1.PodSpec) cluster.PodTemplate {
	tpl := cluster.PodTemplate{
		ServiceAccountName: spec.ServiceAccountName,
		NodeSelector:       spec.NodeSelector,
		RuntimeClassName:   "",
		HostNetwork:        spec.HostNetwork,
		DNSPolicy:          string(spec.DNSPolicy),
	}

	if spec.RuntimeClassName != nil {
		tpl.RuntimeClassName = *spec.RuntimeClassName
	}

	// ImagePullSecrets
	for _, secret := range spec.ImagePullSecrets {
		tpl.ImagePullSecrets = append(tpl.ImagePullSecrets, secret.Name)
	}

	// Tolerations
	for _, t := range spec.Tolerations {
		tol := cluster.Toleration{
			Key:      t.Key,
			Operator: string(t.Operator),
			Value:    t.Value,
			Effect:   string(t.Effect),
		}
		if t.TolerationSeconds != nil {
			tol.TolerationSeconds = t.TolerationSeconds
		}
		tpl.Tolerations = append(tpl.Tolerations, tol)
	}

	// Affinity (简化描述)
	if spec.Affinity != nil {
		tpl.Affinity = &cluster.Affinity{}
		if spec.Affinity.NodeAffinity != nil {
			tpl.Affinity.NodeAffinity = "已配置"
		}
		if spec.Affinity.PodAffinity != nil {
			tpl.Affinity.PodAffinity = "已配置"
		}
		if spec.Affinity.PodAntiAffinity != nil {
			tpl.Affinity.PodAntiAffinity = "已配置"
		}
	}

	// Volumes
	for _, vol := range spec.Volumes {
		v := cluster.VolumeSpec{Name: vol.Name}
		switch {
		case vol.ConfigMap != nil:
			v.Type = "ConfigMap"
			v.Source = vol.ConfigMap.Name
		case vol.Secret != nil:
			v.Type = "Secret"
			v.Source = vol.Secret.SecretName
		case vol.EmptyDir != nil:
			v.Type = "EmptyDir"
		case vol.PersistentVolumeClaim != nil:
			v.Type = "PVC"
			v.Source = vol.PersistentVolumeClaim.ClaimName
		case vol.HostPath != nil:
			v.Type = "HostPath"
			v.Source = vol.HostPath.Path
		case vol.Projected != nil:
			v.Type = "Projected"
		case vol.DownwardAPI != nil:
			v.Type = "DownwardAPI"
		default:
			v.Type = "Other"
		}
		tpl.Volumes = append(tpl.Volumes, v)
	}

	// Containers
	for _, c := range spec.Containers {
		tpl.Containers = append(tpl.Containers, convertContainerDetail(&c))
	}
	tpl.Sidecars = []cluster.ContainerDetail{} // 没有也给空数组：与旧版不带的分得开
	for _, c := range sidecarsOf(spec) {
		tpl.Sidecars = append(tpl.Sidecars, convertContainerDetail(&c))
	}

	return tpl
}

// convertContainerDetail 转换容器详情
func convertContainerDetail(c *corev1.Container) cluster.ContainerDetail {
	cd := cluster.ContainerDetail{
		Name:            c.Name,
		Image:           c.Image,
		ImagePullPolicy: string(c.ImagePullPolicy),
		Command:         c.Command,
		Args:            c.Args,
		WorkingDir:      c.WorkingDir,
	}

	// Ports
	for _, p := range c.Ports {
		cd.Ports = append(cd.Ports, cluster.ContainerPort{
			Name:          p.Name,
			ContainerPort: p.ContainerPort,
			Protocol:      string(p.Protocol),
			HostPort:      p.HostPort,
		})
	}

	// Env
	for _, e := range c.Env {
		ev := cluster.EnvVar{Name: e.Name, Value: e.Value}
		if e.ValueFrom != nil {
			if e.ValueFrom.ConfigMapKeyRef != nil {
				ev.ValueFrom = "configmap:" + e.ValueFrom.ConfigMapKeyRef.Name
			} else if e.ValueFrom.SecretKeyRef != nil {
				ev.ValueFrom = "secret:" + e.ValueFrom.SecretKeyRef.Name
			} else if e.ValueFrom.FieldRef != nil {
				ev.ValueFrom = "field:" + e.ValueFrom.FieldRef.FieldPath
			} else if e.ValueFrom.ResourceFieldRef != nil {
				ev.ValueFrom = "resource:" + e.ValueFrom.ResourceFieldRef.Resource
			}
		}
		cd.Envs = append(cd.Envs, ev)
	}
	for _, src := range c.EnvFrom {
		switch {
		case src.ConfigMapRef != nil:
			cd.EnvFrom = append(cd.EnvFrom, cluster.EnvFromSource{Kind: cluster.EnvFromConfigMap, Name: src.ConfigMapRef.Name, Prefix: src.Prefix})
		case src.SecretRef != nil:
			cd.EnvFrom = append(cd.EnvFrom, cluster.EnvFromSource{Kind: cluster.EnvFromSecret, Name: src.SecretRef.Name, Prefix: src.Prefix})
		}
	}

	// VolumeMounts
	for _, vm := range c.VolumeMounts {
		cd.VolumeMounts = append(cd.VolumeMounts, cluster.VolumeMount{
			Name:      vm.Name,
			MountPath: vm.MountPath,
			SubPath:   vm.SubPath,
			ReadOnly:  vm.ReadOnly,
		})
	}

	// Resources
	if len(c.Resources.Requests) > 0 {
		cd.Requests = make(map[string]string)
		for k, v := range c.Resources.Requests {
			cd.Requests[string(k)] = v.String()
		}
	}
	if len(c.Resources.Limits) > 0 {
		cd.Limits = make(map[string]string)
		for k, v := range c.Resources.Limits {
			cd.Limits[string(k)] = v.String()
		}
	}

	// Probes
	cd.LivenessProbe = convertProbe(c.LivenessProbe, c.Ports)
	cd.ReadinessProbe = convertProbe(c.ReadinessProbe, c.Ports)
	cd.StartupProbe = convertProbe(c.StartupProbe, c.Ports)

	return cd
}

// convertProbe 转换探针；端口写的是名字时按容器声明的端口换成端口号
func convertProbe(probe *corev1.Probe, ports []corev1.ContainerPort) *cluster.Probe {
	if probe == nil {
		return nil
	}
	p := &cluster.Probe{
		InitialDelaySeconds: probe.InitialDelaySeconds,
		PeriodSeconds:       probe.PeriodSeconds,
		TimeoutSeconds:      probe.TimeoutSeconds,
		SuccessThreshold:    probe.SuccessThreshold,
		FailureThreshold:    probe.FailureThreshold,
	}
	if probe.HTTPGet != nil {
		p.Type = "httpGet"
		p.Path = probe.HTTPGet.Path
		p.Scheme = string(probe.HTTPGet.Scheme)
		p.Host = probe.HTTPGet.Host
		p.Port, p.PortName = probePort(probe.HTTPGet.Port, ports)
	} else if probe.TCPSocket != nil {
		p.Type = "tcpSocket"
		p.Host = probe.TCPSocket.Host
		p.Port, p.PortName = probePort(probe.TCPSocket.Port, ports)
	} else if probe.Exec != nil {
		p.Type = "exec"
		p.Command = strings.Join(probe.Exec.Command, " ")
	}
	return p
}

// probePort 探针的端口号，与写的是名字时的那个名字；名字在容器声明的端口里找不到时端口号为 0
func probePort(port intstr.IntOrString, ports []corev1.ContainerPort) (int32, string) {
	if port.Type == intstr.Int {
		return port.IntVal, ""
	}
	for _, p := range ports {
		if p.Name == port.StrVal {
			return p.ContainerPort, port.StrVal
		}
	}
	return 0, port.StrVal
}
