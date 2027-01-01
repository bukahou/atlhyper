// atlhyper_master_v2/model/namespace.go
// Namespace Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// NamespaceItem Namespace 列表项（扁平）
// NamespaceCountCollection 命名空间清单里的个数取自哪一类、那一类这一轮的采集情况（podCount 是从 Pod 这一类数的）：
// 没采到时个数是 0 不代表这个命名空间里没有，沿用时是上次采到的数
type NamespaceCountCollection struct {
	Pods ListCollection `json:"pods"`
}

type NamespaceItem struct {
	Name            string      `json:"name"`
	Status          string      `json:"status"`
	StatusLevel     StatusLevel `json:"statusLevel"`
	PodCount        int         `json:"podCount"`
	LabelCount      int         `json:"labelCount"`
	AnnotationCount int         `json:"annotationCount"`
	CreatedAt       string      `json:"createdAt"`
}
