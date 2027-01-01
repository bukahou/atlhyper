package handler

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 裁剪规则只在这里定（自定告警条件的名字与阈值见 CanSeeConditionSpecifics）：
//   - 「谁做的」（处理人、批准人、操作人、修改人、转交留言）与方案本身：与变更记录的操作人、指令历史同一条权限（1 级）
//   - 方案里 AI 写的标题与理由：与调查报告同级（2 级）
const (
	PermOperatorsRead   = middleware.PermCommandsRead
	PermAIReasoningRead = middleware.PermAIAnalyze
)

// CanSeeOperators 这次请求的人能不能看「谁做的」与方案
func CanSeeOperators(r *http.Request) bool { return callerCan(r, PermOperatorsRead) }

// CanManageIncidents 这次请求的人能不能认领、转交、放手事件（aiops.OwnerManagePermission）
func CanManageIncidents(r *http.Request) bool {
	return callerCan(r, middleware.Permission(aiops.OwnerManagePermission))
}

// CanReadAudit 这次请求的人有没有审计权限（设置的修改给出谁改的、前后的值）
func CanReadAudit(r *http.Request) bool { return callerCan(r, middleware.PermAuditRead) }

// CanReadTraceContent 这次请求的人能不能看链路内容级的部分（调用别人出的错，被调的路径等）
func CanReadTraceContent(r *http.Request) bool { return callerCan(r, middleware.PermTracesRead) }

// CanSeeConditionSpecifics 这次请求的人能不能看自定告警条件的名字与阈值（aiops.ConditionSpecificsPermission，与通知设置同档）
func CanSeeConditionSpecifics(r *http.Request) bool {
	return callerCan(r, middleware.Permission(aiops.ConditionSpecificsPermission))
}

// CanReadInvestigation 这次请求的人能不能读调查结论（model.InvestigationPermission）：事件时间线里被退回各处的原因按它裁
func CanReadInvestigation(r *http.Request) bool {
	return callerCan(r, middleware.Permission(model.InvestigationPermission))
}

// CanSeeAIReasoning 这次请求的人能不能看方案里 AI 写的标题与理由
func CanSeeAIReasoning(r *http.Request) bool { return callerCan(r, PermAIReasoningRead) }
