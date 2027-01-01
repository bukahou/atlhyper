package chain

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// spread_service.go 「怎么传开的」每一处是哪个服务，页面照它画图标与颜色

// serviceKinds 说的是一个服务的几种对象：服务自己、它的运行时、跑它的工作负载
var serviceKinds = map[string]bool{"service": true, "runtime": true, "deployment": true, "statefulset": true, "daemonset": true}

func laneService(e *model.ChainEntity) *model.SpreadService {
	if !serviceKinds[e.Kind] {
		return nil
	}
	return &model.SpreadService{Namespace: e.Namespace, Name: e.Name, Environment: e.Environment}
}

func subjectService(detail *aiops.IncidentDetail) *model.SpreadService {
	e := model.ChainEntity{Kind: detail.SubjectType, Namespace: detail.SubjectNamespace, Name: detail.SubjectName}
	if id, ok := aiops.ParseServiceKey(detail.Subject); ok {
		e.Environment = id.Env
	}
	return laneService(&e)
}
