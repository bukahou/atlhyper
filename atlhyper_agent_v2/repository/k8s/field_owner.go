package k8s

import (
	"encoding/json"
	"sort"
	"strings"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// workloadManagersOf 同 fieldManagersOf，另带每个管理者管着的字段里会被方案改的那几种（副本数、镜像、资源量、写指令留下的标记）：
// 主控按它认方案改过的字段之后又被谁写过（哪怕写回同样的值）
func workloadManagersOf(entries []metav1.ManagedFieldsEntry) []cluster.FieldManager {
	return managersOf(entries, ownedPlanFields)
}

// fieldSet managedFields 的字段集合：键 "f:<字段>" 或列表项 "k:{...}"，值是下一层
type fieldSet map[string]json.RawMessage

func (s fieldSet) child(key string) fieldSet {
	var out fieldSet
	if raw, ok := s[key]; ok && json.Unmarshal(raw, &out) == nil {
		return out
	}
	return nil // 没有这一层，或不是一层（格式变了）：当作不管着
}

// ownedPlanFields 从字段集合里挑出会被方案改的那几种（写法见 model_v3/cluster/field_owner.go）
func ownedPlanFields(fields *metav1.FieldsV1) []string {
	if fields == nil {
		return nil
	}
	var root fieldSet
	if json.Unmarshal(fields.Raw, &root) != nil {
		return nil
	}
	var out []string
	if _, ok := root.child("f:metadata").child("f:annotations")["f:"+command.AnnotationCommandID]; ok {
		out = append(out, cluster.FieldAnnotation(command.AnnotationCommandID))
	}
	spec := root.child("f:spec")
	if _, ok := spec["f:replicas"]; ok {
		out = append(out, cluster.FieldReplicas)
	}
	containers := spec.child("f:template").child("f:spec").child("f:containers")
	for key := range containers {
		var item struct {
			Name string `json:"name"`
		}
		if !strings.HasPrefix(key, "k:") || json.Unmarshal([]byte(key[len("k:"):]), &item) != nil || item.Name == "" {
			continue
		}
		owned := containers.child(key)
		if _, ok := owned["f:image"]; ok {
			out = append(out, cluster.FieldImage(item.Name))
		}
		for _, part := range []string{"requests", "limits"} {
			for k := range owned.child("f:resources").child("f:" + part) {
				if res, ok := strings.CutPrefix(k, "f:"); ok {
					out = append(out, cluster.FieldResource(item.Name, part, res))
				}
			}
		}
	}
	sort.Strings(out)
	return out
}
