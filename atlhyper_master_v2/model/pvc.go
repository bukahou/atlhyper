// atlhyper_master_v2/model/pvc.go
// PersistentVolumeClaim Web API 响应类型（camelCase JSON tag，扁平结构）
package model

// PVCItem PersistentVolumeClaim 列表项
type PVCItem struct {
	Name              string   `json:"name"`
	Namespace         string   `json:"namespace"`
	Phase             string   `json:"phase"`
	// Status 由阶段判：bound（正常）、pending（警告）、lost（错误）、unknown
	Status ViewStatus `json:"status"`
	VolumeName        string   `json:"volumeName"`
	StorageClass      string   `json:"storageClass"`
	AccessModes       []string `json:"accessModes"`
	RequestedCapacity string   `json:"requestedCapacity"`
	ActualCapacity    string   `json:"actualCapacity"`
	CreatedAt         string   `json:"createdAt"`
	Age               string   `json:"age"`
}
