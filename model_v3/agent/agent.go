// Package agent 定义 Agent 状态和集群信息模型
package agent

import (
	"time"
)

// AgentStatus Agent 连接状态
type AgentStatus struct {
	ClusterID     string    `json:"clusterId"`
	Status        string    `json:"status"`
	LastHeartbeat time.Time `json:"lastHeartbeat"`
	LastSnapshot  time.Time `json:"lastSnapshot"`
	Version       string    `json:"version"` // Agent 心跳里自报的版本；旧版 Agent 不报时为空
}

const (
	StatusOnline  = "online"
	StatusOffline = "offline"
)

func (a *AgentStatus) IsOnline() bool { return a.Status == StatusOnline }

// AgentInfo Agent 信息（列表用）
type AgentInfo struct {
	ClusterID     string    `json:"clusterId"`
	Status        string    `json:"status"`
	LastHeartbeat time.Time `json:"lastHeartbeat"`
	LastSnapshot  time.Time `json:"lastSnapshot"`
	Version       string    `json:"version"` // Agent 心跳里自报的版本；旧版 Agent 不报时为空
}

// HeartbeatRequest Agent 心跳的请求体（Agent 与 Master 共用这一份定义）。
// 旧版 Agent 不带请求体，Master 按空值处理。
type HeartbeatRequest struct {
	Version string `json:"version"`
}

// ClusterInfo 集群基础信息（列表展示）
type ClusterInfo struct {
	ClusterID     string    `json:"clusterId"`
	Status        string    `json:"status"`
	LastSeen      time.Time `json:"lastSeen"`
	NodeCount     int       `json:"nodeCount"`
	PodCount      int       `json:"podCount"`
	OTelAvailable bool      `json:"otelAvailable"`
}
