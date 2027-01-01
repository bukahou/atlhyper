// converter_pod_refs.go Pod 与 Pod 模板共用：卷、整份引入的环境变量。

package k8s

import (
	"AtlHyper/model_v3/cluster"

	corev1 "k8s.io/api/core/v1"
)

// convertVolumes 卷的类型与来源；没有卷时为 nil
func convertVolumes(volumes []corev1.Volume) []cluster.VolumeSpec {
	var out []cluster.VolumeSpec
	for i := range volumes {
		vol := &volumes[i]
		v := cluster.VolumeSpec{Name: vol.Name, Secrets: secretsBehind(vol)}
		switch {
		case vol.ConfigMap != nil:
			v.Type = "ConfigMap"
			v.Source = vol.ConfigMap.Name
		case vol.Secret != nil:
			v.Type = cluster.VolumeTypeSecret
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
		out = append(out, v)
	}
	return out
}

// secretsBehind 不是 Secret 卷、但也引用着 Secret 的卷引用了哪几个
func secretsBehind(vol *corev1.Volume) []string {
	var names []string
	ref := func(r *corev1.LocalObjectReference) {
		if r != nil && r.Name != "" {
			names = append(names, r.Name)
		}
	}
	if vol.Projected != nil {
		for i := range vol.Projected.Sources {
			if s := vol.Projected.Sources[i].Secret; s != nil {
				ref(&s.LocalObjectReference)
			}
		}
	}
	if vol.CSI != nil {
		ref(vol.CSI.NodePublishSecretRef)
	}
	if vol.FlexVolume != nil {
		ref(vol.FlexVolume.SecretRef)
	}
	if vol.CephFS != nil {
		ref(vol.CephFS.SecretRef)
	}
	if vol.RBD != nil {
		ref(vol.RBD.SecretRef)
	}
	if vol.ISCSI != nil {
		ref(vol.ISCSI.SecretRef)
	}
	if vol.AzureFile != nil && vol.AzureFile.SecretName != "" {
		names = append(names, vol.AzureFile.SecretName)
	}
	return names
}

// convertEnvFrom 整份引用的 ConfigMap / Secret；没有时为 nil
func convertEnvFrom(sources []corev1.EnvFromSource) []cluster.EnvFromSource {
	var out []cluster.EnvFromSource
	for _, src := range sources {
		switch {
		case src.ConfigMapRef != nil:
			out = append(out, cluster.EnvFromSource{Kind: cluster.EnvFromConfigMap, Name: src.ConfigMapRef.Name, Prefix: src.Prefix})
		case src.SecretRef != nil:
			out = append(out, cluster.EnvFromSource{Kind: cluster.EnvFromSecret, Name: src.SecretRef.Name, Prefix: src.Prefix})
		}
	}
	return out
}
