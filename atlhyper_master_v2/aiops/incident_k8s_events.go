// atlhyper_master_v2/aiops/incident_k8s_events.go
// 一起事件进行期间记下的成员 K8s 事件：K8s 只保留约 1 小时，事后看证据、写调查与复盘时读这一份
package aiops

import "time"

// 每起事件记下的 K8s 事件最多几行、文字最多几个字节；到上限后不再新增（已有的行照常更新首次 / 最近 / 次数）
const (
	IncidentK8sEventsMax       = 200
	IncidentK8sEventMessageMax = 1024
)

// IncidentK8sEvent 一条记下的 K8s 事件（按对象、原因、消息类别去重，文字是先记下的那条）。FirstAt / LastAt / Count 是 K8s 事件自己记的
type IncidentK8sEvent struct {
	InvolvedKind string    `json:"involvedKind"`
	Namespace    string    `json:"namespace"`
	Name         string    `json:"name"`
	Type         string    `json:"type"`
	Reason       string    `json:"reason"`
	Message      string    `json:"message"`
	FirstAt      time.Time `json:"firstAt"`
	LastAt       time.Time `json:"lastAt"`
	Count        int64     `json:"count"`
}
