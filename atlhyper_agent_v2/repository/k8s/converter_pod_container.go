// converter_pod_container.go Pod 里一个容器的规格与运行状态合成一条。

package k8s

import (
	"time"

	"AtlHyper/model_v3/cluster"

	corev1 "k8s.io/api/core/v1"
)

// convertPodContainer 转换 Pod 容器（合并 spec 和 status）
func convertPodContainer(spec *corev1.Container, status corev1.ContainerStatus) cluster.PodContainerDetail {
	cd := cluster.PodContainerDetail{
		// 从 spec 获取
		Name:            spec.Name,
		Image:           spec.Image,
		SpecImage:       spec.Image,
		ImagePullPolicy: string(spec.ImagePullPolicy),
		Command:         spec.Command,
		Args:            spec.Args,
		WorkingDir:      spec.WorkingDir,
	}

	// Ports
	for _, p := range spec.Ports {
		cd.Ports = append(cd.Ports, cluster.ContainerPort{
			Name:          p.Name,
			ContainerPort: p.ContainerPort,
			Protocol:      string(p.Protocol),
			HostPort:      p.HostPort,
		})
	}

	// Env
	for _, e := range spec.Env {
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
	cd.EnvFrom = convertEnvFrom(spec.EnvFrom)

	// VolumeMounts
	for _, vm := range spec.VolumeMounts {
		cd.VolumeMounts = append(cd.VolumeMounts, cluster.VolumeMount{
			Name:      vm.Name,
			MountPath: vm.MountPath,
			SubPath:   vm.SubPath,
			ReadOnly:  vm.ReadOnly,
		})
	}

	// Resources
	if len(spec.Resources.Requests) > 0 {
		cd.Requests = make(map[string]string)
		for k, v := range spec.Resources.Requests {
			cd.Requests[string(k)] = v.String()
		}
	}
	if len(spec.Resources.Limits) > 0 {
		cd.Limits = make(map[string]string)
		for k, v := range spec.Resources.Limits {
			cd.Limits[string(k)] = v.String()
		}
	}

	// Probes
	cd.LivenessProbe = convertProbe(spec.LivenessProbe, spec.Ports)
	cd.ReadinessProbe = convertProbe(spec.ReadinessProbe, spec.Ports)
	cd.StartupProbe = convertProbe(spec.StartupProbe, spec.Ports)

	// 从 status 获取运行状态
	if status.Name != "" {
		cd.Image = status.Image // 使用实际运行的镜像（spec 写的另记在 SpecImage）
		cd.ImageID = status.ImageID
		cd.Ready = status.Ready
		cd.RestartCount = status.RestartCount

		// 确定状态
		if status.State.Running != nil {
			cd.State = "running"
		} else if status.State.Waiting != nil {
			cd.State = "waiting"
			cd.StateReason = status.State.Waiting.Reason
			cd.StateMessage = status.State.Waiting.Message
		} else if status.State.Terminated != nil {
			cd.State = "terminated"
			cd.StateReason = status.State.Terminated.Reason
			cd.StateMessage = status.State.Terminated.Message
		}

		// 上次终止信息
		if status.LastTerminationState.Terminated != nil {
			cd.LastTerminationReason = status.LastTerminationState.Terminated.Reason
			cd.LastTerminationMessage = status.LastTerminationState.Terminated.Message
			code := status.LastTerminationState.Terminated.ExitCode
			cd.LastTerminationExitCode = &code
			if !status.LastTerminationState.Terminated.FinishedAt.IsZero() {
				cd.LastTerminationTime = status.LastTerminationState.Terminated.FinishedAt.Format(time.RFC3339)
			}
		}
	}

	return cd
}
