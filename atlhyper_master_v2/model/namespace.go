// atlhyper_master_v2/model/namespace.go
// Namespace Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// NamespaceItem Namespace 列表项（扁平）
type NamespaceItem struct {
	Name            string      `json:"name"`
	Status          string      `json:"status"`
	StatusLevel     StatusLevel `json:"statusLevel"`
	PodCount        int         `json:"podCount"`
	LabelCount      int         `json:"labelCount"`
	AnnotationCount int         `json:"annotationCount"`
	CreatedAt       string      `json:"createdAt"`
}
