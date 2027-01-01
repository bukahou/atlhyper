package cluster

import (
	"time"

	"AtlHyper/model_v3/kube"
)

// Event K8s Event 资源模型
type Event struct {
	kube.CommonMeta
	Type           string           `json:"type"`
	Reason         string           `json:"reason"`
	Message        string           `json:"message"`
	Source         string           `json:"source,omitempty"`
	InvolvedObject kube.ResourceRef `json:"involvedObject"`
	Count          int32            `json:"count"`
	FirstTimestamp time.Time        `json:"firstTimestamp"`
	LastTimestamp  time.Time        `json:"lastTimestamp"`
}

func (e *Event) IsWarning() bool { return e.Type == "Warning" }

func (e *Event) IsCritical() bool {
	if e.Type != "Warning" {
		return false
	}
	switch e.Reason {
	case "Failed", "FailedScheduling", "FailedMount", "FailedAttachVolume",
		"OOMKilled", "BackOff", "CrashLoopBackOff", "Unhealthy", "NodeNotReady":
		return true
	}
	return false
}
