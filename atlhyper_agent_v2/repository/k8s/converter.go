// converter.go 各资源转换共用的几样：元数据、时长的写法、字段归谁管。每种资源的转换在 converter_<资源>.go。

package k8s

import (
	"fmt"
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// formatDuration 格式化时间间隔为人类可读格式
func formatDuration(d time.Duration) string {
	days := int(d.Hours() / 24)
	if days > 0 {
		return fmt.Sprintf("%dd", days)
	}
	hours := int(d.Hours())
	if hours > 0 {
		return fmt.Sprintf("%dh", hours)
	}
	minutes := int(d.Minutes())
	if minutes > 0 {
		return fmt.Sprintf("%dm", minutes)
	}
	return "0m"
}

// =============================================================================
// 辅助函数
// =============================================================================

// buildCommonMeta 构建公共元数据
//
// 所有资源转换函数都调用此函数构建 CommonMeta。
//
// 注意: NodeName, OwnerKind, OwnerName 等关联字段
// 需要在各资源的转换函数中单独设置。
func buildCommonMeta(uid, name, namespace, kind string, labels map[string]string, createdAt interface{}) model_v3.CommonMeta {
	meta := model_v3.CommonMeta{
		UID:       uid,
		Name:      name,
		Namespace: namespace,
		Kind:      kind,
		Labels:    labels,
	}

	// 处理时间类型
	switch t := createdAt.(type) {
	case time.Time:
		meta.CreatedAt = t
	}

	return meta
}

// isPodReady 判断 Pod 是否 Ready
//
// 通过检查 Pod 的 Conditions 中是否存在 Ready=True 来判断。
// Pod Ready 意味着所有容器都已就绪，可以接收流量。
func isPodReady(pod *corev1.Pod) bool {
	for _, cond := range pod.Status.Conditions {
		if cond.Type == corev1.PodReady {
			return cond.Status == corev1.ConditionTrue
		}
	}
	return false
}

// fieldManagersOf managedFields → 谁最近改过它（Master 判变更的来源用）。status 子资源只有控制器写状态，不报；
// 不带字段集合（只要「谁、什么时候」）
func fieldManagersOf(entries []metav1.ManagedFieldsEntry) []cluster.FieldManager {
	return managersOf(entries, nil)
}

// managersOf 同 fieldManagersOf；fields 非 nil 时另带它从字段集合里挑出的几种
func managersOf(entries []metav1.ManagedFieldsEntry, fields func(*metav1.FieldsV1) []string) []cluster.FieldManager {
	var out []cluster.FieldManager
	for _, e := range entries {
		if e.Subresource == "status" || e.Manager == "" {
			continue
		}
		fm := cluster.FieldManager{Manager: e.Manager, Operation: string(e.Operation), Subresource: e.Subresource}
		if e.Time != nil {
			t := e.Time.Time.UTC()
			fm.Time = &t
		}
		if fields != nil {
			fm.Fields = fields(e.FieldsV1)
		}
		out = append(out, fm)
	}
	return out
}
