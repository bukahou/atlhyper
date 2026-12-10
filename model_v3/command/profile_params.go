package command

import (
	"fmt"
	"slices"
)

// 剖析的种类（Go 的 net/http/pprof 提供的三种）
const (
	ProfileCPU       = "cpu"
	ProfileHeap      = "heap"
	ProfileGoroutine = "goroutine"
)

// ProfileKinds 能抓的剖析种类
var ProfileKinds = []string{ProfileCPU, ProfileHeap, ProfileGoroutine}

// ProfileCPUSeconds CPU 剖析能选的秒数（抓取时长 + 15 秒要在网关的写超时之内）
var ProfileCPUSeconds = []int{10, 30}

// ProfilePortName 容器上剖析端口的名字（K8s 原生的写法：容器端口按名字找）
const ProfilePortName = "pprof"

// CaptureProfileParams capture_profile 指令的参数（目标 Pod 在 Command.Namespace / Name）
type CaptureProfileParams struct {
	Kind    string `json:"kind"`
	Seconds int    `json:"seconds,omitempty"` // 只有 CPU 剖析用
}

// ToParams 转成 Command.Params
func (p CaptureProfileParams) ToParams() map[string]any { return toParams(p) }

// Validate 种类在名单里；CPU 的秒数只能取 ProfileCPUSeconds，其余种类不带秒数
func (p CaptureProfileParams) Validate() error {
	if !slices.Contains(ProfileKinds, p.Kind) {
		return fmt.Errorf("未知的剖析种类 %q", p.Kind)
	}
	if p.Kind == ProfileCPU {
		if !slices.Contains(ProfileCPUSeconds, p.Seconds) {
			return fmt.Errorf("CPU 剖析的秒数只能是 %v", ProfileCPUSeconds)
		}
	} else if p.Seconds != 0 {
		return fmt.Errorf("%s 剖析不带秒数", p.Kind)
	}
	return nil
}

// Path /debug/pprof/ 下的路径（CPU 带秒数）
func (p CaptureProfileParams) Path() string {
	if p.Kind == ProfileCPU {
		return fmt.Sprintf("profile?seconds=%d", p.Seconds)
	}
	return p.Kind
}
