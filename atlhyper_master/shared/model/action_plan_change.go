// action_plan_change.go 方案里的改动：能改什么、对哪类对象、参数、能不能改回去，与换算成下发的指令。

package model

import (
	"fmt"
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/model_v3/command"
)

// 改动的类型
const (
	ChangeScale        = "scale"
	ChangeUpdateImage  = "update_image"
	ChangeRestart      = "restart"
	ChangeSetResources = "set_resources"
	// ChangeRollbackImage 回到上一次的镜像：镜像不由请求给，建方案时从对象的版本历史里找（只有 Deployment 有，名下的 ReplicaSet）
	ChangeRollbackImage = "rollback_image"
	// ChangeCaptureProfile 抓一次剖析（只读，不改对象）：连这个服务一个 Pod 的剖析端口抓一次，结果挂回方案。
	// Target 是服务所属的工作负载（审计、页面显示用）；只由规则建，调查与手动建方案都不能提
	ChangeCaptureProfile = "capture_profile"
)

// PlanChangeKinds 所有改动类型（规格的枚举与它一致）
var PlanChangeKinds = []string{ChangeScale, ChangeUpdateImage, ChangeRestart, ChangeSetResources, ChangeRollbackImage, ChangeCaptureProfile}

// ReportChangeKinds 调查（交报告工具）能提的改动类型（工具的枚举与它一致）：抓剖析只由规则提
var ReportChangeKinds = []string{ChangeScale, ChangeUpdateImage, ChangeRestart, ChangeSetResources, ChangeRollbackImage}

// PlanChangeLabel 改动类型的叫法（给模型读的上下文与工具结果用）；没登记的写「改动」
func PlanChangeLabel(kind string) string {
	return PlanChangeLabelIn(wording.Of(wording.Default), kind)
}

// PlanChangeLabelIn 同 PlanChangeLabel，用一种语言写
func PlanChangeLabelIn(c *wording.Copy, kind string) string {
	if l, ok := c.Words.PlanChanges[kind]; ok {
		return l
	}
	return c.Words.PlanChangeOther
}

// PlanTargetKinds 能改的对象类型（与 Agent 的写动作同一份；DaemonSet 不能 scale，见 command.CheckTargetKind）
var PlanTargetKinds = command.WorkloadKinds

// PlanTarget 改哪个对象
type PlanTarget struct {
	Kind      string `json:"kind" jsonschema:"对象类型：Deployment / StatefulSet / DaemonSet（DaemonSet 不能 scale）"`
	Namespace string `json:"namespace" jsonschema:"命名空间"`
	Name      string `json:"name" jsonschema:"名字"`
}

// PlanChange 一个改动（按 kind 用不同的字段；缺字段即拒绝，⛔ 不按零值去执行）
type PlanChange struct {
	Kind      string            `json:"kind" jsonschema:"scale = 改副本数；update_image = 换镜像；restart = 滚动重启；set_resources = 改容器的 requests / limits；rollback_image = 回到上一次的镜像（只对 Deployment，不给 image，由版本历史定）"`
	Target    PlanTarget        `json:"target"`
	Container string            `json:"container,omitempty" jsonschema:"update_image / set_resources / rollback_image 必填：容器名"`
	Replicas  *int32            `json:"replicas,omitempty" jsonschema:"scale 必填：改成几个副本"`
	Image     string            `json:"image,omitempty" jsonschema:"update_image 必填：新镜像"`
	Requests  map[string]string `json:"requests,omitempty" jsonschema:"set_resources：改成的 requests（只写要改的项，键是 cpu / memory，值是 K8s 数量写法如 512Mi）"`
	Limits    map[string]string `json:"limits,omitempty" jsonschema:"set_resources：改成的 limits（只写要改的项，cpu / memory）"`
	// 以下几项只有 capture_profile 用（CaptureProfileFields，交报告工具不提供，见 enricher）：服务的链路名、抓哪个 Pod（空 = 批准时再选）、
	// 剖析种类与秒数、服务的命名空间与环境。capture_profile 的 Target 是服务背后的 K8s 工作负载（命名空间是 K8s 落点）；
	// 不带 serviceNamespace 的是加这一项之前建的方案，那时 Target.Namespace 记的是服务的命名空间（ProfileService 照此读）
	Service     string `json:"service,omitempty"`
	Pod         string `json:"pod,omitempty"`
	ProfileKind string `json:"profileKind,omitempty"`
	Seconds     int    `json:"seconds,omitempty"`
	// ServiceNamespace 服务的命名空间（链路里的，可能与 K8s 落点不同；空串 = 服务没报命名空间）
	ServiceNamespace *string `json:"serviceNamespace,omitempty"`
	// Environment 服务的环境（空串 = 没报环境）；不带 = 不分环境（以前建的方案都是这样）
	Environment *string `json:"environment,omitempty"`
}

// CaptureProfileFields 只有 capture_profile 用的几项（JSON 名）：别的改动不许带，交报告工具不给模型
var CaptureProfileFields = []string{"service", "pod", "profileKind", "seconds", "serviceNamespace", "environment"}

// ProfileService capture_profile 抓的是哪个服务：服务的命名空间与环境（nil = 不分环境）。
// 加 serviceNamespace 之前建的方案按 Target.Namespace（那时记的就是服务的命名空间）
func (c PlanChange) ProfileService() (namespace string, env *string) {
	if c.ServiceNamespace != nil {
		return *c.ServiceNamespace, c.Environment
	}
	return c.Target.Namespace, c.Environment
}

// Validate 按 kind 校验，返回第一处问题（各处见 Problems）；参数校验与 Agent 执行前用的是同一套（model_v3/command）
func (c PlanChange) Validate() error {
	if problems := c.Problems(); len(problems) > 0 {
		return problems[0].Err
	}
	return nil
}

// Command 这个改动对应的指令动作与参数
func (c PlanChange) Command() (action string, params command.QueryParams, err error) {
	switch c.Kind {
	case ChangeScale:
		return command.ActionScale, command.ScaleParams{Replicas: c.Replicas}, nil
	case ChangeUpdateImage:
		return command.ActionUpdateImage, command.UpdateImageParams{Container: c.Container, Image: c.Image}, nil
	case ChangeRestart:
		return command.ActionRestart, nil, nil
	case ChangeSetResources:
		return command.ActionSetResources, command.SetResourcesParams{Container: c.Container, Requests: c.Requests, Limits: c.Limits}, nil
	case ChangeRollbackImage:
		return command.ActionUpdateImage, command.UpdateImageParams{Container: c.Container, Image: c.Image}, nil
	case ChangeCaptureProfile:
		return command.ActionCaptureProfile, command.CaptureProfileParams{Kind: c.ProfileKind, Seconds: c.Seconds}, nil
	}
	return "", nil, fmt.Errorf("未知的改动类型 %q", c.Kind)
}

// RollbackKinds 有版本历史、能「回到上一次的镜像」的对象类型
var RollbackKinds = []string{"Deployment"}

// ChangeTargetKinds 这种改动能对哪些对象类型做（方案校验、白名单校验、设置页的可选项都按它）
func ChangeTargetKinds(change string) []string {
	if change == ChangeCaptureProfile {
		return slices.Clone(PlanTargetKinds) // 抓的是名下的 Pod，对象只用来写明是谁
	}
	action, _, err := PlanChange{Kind: change}.Command()
	if err != nil {
		return nil
	}
	kinds := []string{}
	for _, k := range PlanTargetKinds {
		if command.CheckTargetKind(action, k) != nil || (change == ChangeRollbackImage && !slices.Contains(RollbackKinds, k)) {
			continue
		}
		kinds = append(kinds, k)
	}
	return kinds
}

// 改不回去的原因（ActionPlan.IrreversibleReason）
const (
	PlanIrreversibleRestart       = "restart"        // 重启做了就做了，只能观察
	PlanIrreversibleUnset         = "unset_before"   // 改的项里有原来没设值的，改回去没法把它删掉
	PlanIrreversibleTargetMissing = "target_missing" // 对象或容器不在快照里（这一类这一轮采到了）：批准时同一核对会拦下
	// PlanIrreversibleTargetUnverified 对象或容器不在快照的列表里，而这一类这一轮没采到或还没有快照：
	// 批准时核对不了，照样执行，记不下原值
	PlanIrreversibleTargetUnverified = "target_unverified"
	PlanIrreversibleReadOnly         = "read_only" // 只读（抓剖析），不改任何东西，用不着改回
)

// Reversible 这种改动能不能改回去（重启做了就做了，只能观察；抓剖析只读）；具体到某个对象还要看原值，见 actions
func (c PlanChange) Reversible() bool {
	return c.Kind != ChangeRestart && c.Kind != ChangeCaptureProfile
}

// IsReadOnly 只读的改动（抓剖析）：不查 Argo、不记原值、不观察
func (c PlanChange) IsReadOnly() bool { return c.Kind == ChangeCaptureProfile }

// ChangesTarget 做成了就动过对象的改动：认得的种类里去掉只读的；认不出种类的不算
func (c PlanChange) ChangesTarget() bool {
	return slices.Contains(PlanChangeKinds, c.Kind) && !c.IsReadOnly()
}

// EntityKey 改动对象的实体键（与 AIOps 同一写法：namespace/类型小写/名字）。
// 抓剖析用服务的实体键：它不改对象，不该与改同一工作负载的方案互斥（同一对象同时只能一个方案在执行 / 观察）
func (c PlanChange) EntityKey() string {
	if c.Kind == ChangeCaptureProfile {
		// 服务实体键（与事件里这个服务同一个键；带环境时环境进名字段）。以前建的方案（没有服务命名空间与环境）与以前逐字相同
		ns, env := c.ProfileService()
		e := ""
		if env != nil {
			e = *env
		}
		return aiops.ServiceKey(ns, c.Service, e)
	}
	return c.WorkloadKey()
}

// WorkloadKey 改动落在哪个工作负载上（实体键）；抓剖析时是服务落在的那个工作负载
func (c PlanChange) WorkloadKey() string {
	return c.Target.Namespace + "/" + lowerKind(c.Target.Kind) + "/" + c.Target.Name
}

func lowerKind(k string) string {
	b := []byte(k)
	for i, ch := range b {
		if ch >= 'A' && ch <= 'Z' {
			b[i] = ch + 'a' - 'A'
		}
	}
	return string(b)
}
