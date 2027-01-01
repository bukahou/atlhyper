// converter_config.go ConfigMap 与 Secret → cluster.ConfigMap / cluster.Secret。

package k8s

import (
	"AtlHyper/model/cluster"

	corev1 "k8s.io/api/core/v1"
)

// =============================================================================
// ConfigMap 转换
// =============================================================================

// ConvertConfigMap 转换 K8s ConfigMap 到 model/cluster
func ConvertConfigMap(k8sCm *corev1.ConfigMap) cluster.ConfigMap {
	cm := cluster.ConfigMap{
		CommonMeta: buildCommonMeta(
			string(k8sCm.UID),
			k8sCm.Name,
			k8sCm.Namespace,
			"ConfigMap",
			k8sCm.Labels,
			k8sCm.CreationTimestamp.Time,
		),
		ResourceVersion: k8sCm.ResourceVersion,
		FieldManagers:   fieldManagersOf(k8sCm.ManagedFields),
	}

	// 只存键与每个值的字节数，不存值；二进制的键同样只给大小
	if n := len(k8sCm.Data) + len(k8sCm.BinaryData); n > 0 {
		cm.KeySizes = make(map[string]int64, n)
	}
	for key, v := range k8sCm.Data {
		cm.DataKeys = append(cm.DataKeys, key)
		cm.KeySizes[key] = int64(len(v))
	}
	for key, v := range k8sCm.BinaryData {
		cm.DataKeys = append(cm.DataKeys, key)
		cm.BinaryKeys = append(cm.BinaryKeys, key)
		cm.KeySizes[key] = int64(len(v))
	}

	return cm
}

// =============================================================================
// Secret 转换
// =============================================================================

// ConvertSecret 转换 K8s Secret 到 model/cluster
func ConvertSecret(k8sSecret *corev1.Secret) cluster.Secret {
	secret := cluster.Secret{
		CommonMeta: buildCommonMeta(
			string(k8sSecret.UID),
			k8sSecret.Name,
			k8sSecret.Namespace,
			"Secret",
			k8sSecret.Labels,
			k8sSecret.CreationTimestamp.Time,
		),
		Type:            string(k8sSecret.Type),
		ResourceVersion: k8sSecret.ResourceVersion,
		FieldManagers:   fieldManagersOf(k8sSecret.ManagedFields),
	}

	// 只存 key，不存 value
	for key := range k8sSecret.Data {
		secret.DataKeys = append(secret.DataKeys, key)
	}

	return secret
}
