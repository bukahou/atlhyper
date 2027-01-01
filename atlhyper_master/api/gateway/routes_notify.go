package gateway

import (
	adminHandler "AtlHyper/atlhyper_master/api/gateway/handler/admin"
	settingsHandler "AtlHyper/atlhyper_master/api/gateway/handler/settings"
	"AtlHyper/atlhyper_master/store/database"
)

// registerNotifyRoutes 通知设置：策略、告警条件、自带检测的开关、送达记录、接收人、路由规则、静默、维护时段（读写同一权限；非 GET 一律审计）
func (r *Router) registerNotifyRoutes() {
	notifyH := adminHandler.NewNotifyHandler(r.service, r.service)
	if r.notifyTester != nil {
		notifyH.SetTester(r.notifyTester)
	}
	r.route(mGet, pNotifyManage, "/api/v2/notify/policy", notifyH.GetPolicy)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/policy", "update", "notify_policy", notifyH.UpdatePolicy)
	conditionsH := settingsHandler.NewConditionsHandler(r.conditions)
	r.route(mGet, pNotifyManage, "/api/v2/notify/conditions", conditionsH.List)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/conditions", "create", database.AuditResourceAlertCondition, conditionsH.Create)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/conditions/preview", "preview", database.AuditResourceAlertCondition, conditionsH.Preview)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/conditions/{id}", "update", database.AuditResourceAlertCondition, conditionsH.Update)
	r.routeAudited(mDelete, pNotifyManage, "/api/v2/notify/conditions/{id}", "delete", database.AuditResourceAlertCondition, conditionsH.Delete)
	detectorsH := settingsHandler.NewDetectorsHandler(r.detectors)
	r.route(mGet, pNotifyManage, "/api/v2/notify/detectors", detectorsH.List)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/detectors/{key}", "update", database.AuditResourceDetector, detectorsH.Update)
	r.route(mGet, pNotifyManage, "/api/v2/notify/deliveries", notifyH.ListDeliveries)
	r.route(mGet, pNotifyManage, "/api/v2/notify/deliveries/{id}/message", notifyH.GetDeliveryMessage)
	r.route(mGet, pNotifyManage, "/api/v2/notify/outline", notifyH.GetOutline)
	r.route(mGet, pNotifyManage, "/api/v2/notify/smtp", notifyH.GetSMTP)
	r.routeAudited(mPut, pMailManage, "/api/v2/notify/smtp", "update", "notify_smtp", notifyH.UpdateSMTP)
	r.route(mGet, pNotifyManage, "/api/v2/notify/receivers", notifyH.ListReceivers)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/receivers", "create", "notify_receiver", notifyH.CreateReceiver)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/receivers/{id}", "update", "notify_receiver", notifyH.UpdateReceiver)
	r.routeAudited(mDelete, pNotifyManage, "/api/v2/notify/receivers/{id}", "delete", "notify_receiver", notifyH.DeleteReceiver)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/receivers/{id}/test", "execute", "notify_test", notifyH.TestReceiver)
	r.route(mGet, pNotifyManage, "/api/v2/notify/rules", notifyH.ListRules)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/rules", "create", "notify_rule", notifyH.CreateRule)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/rules/order", "update", "notify_rule_order", notifyH.ReorderRules)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/rules/match", "read", "notify_rule_match", notifyH.MatchRule)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/rules/{id}", "update", "notify_rule", notifyH.UpdateRule)
	r.routeAudited(mDelete, pNotifyManage, "/api/v2/notify/rules/{id}", "delete", "notify_rule", notifyH.DeleteRule)
	r.route(mGet, pNotifyManage, "/api/v2/notify/silences", notifyH.ListSilences)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/silences", "create", "notify_silence", notifyH.CreateSilence)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/silences/{id}/expire", "update", "notify_silence", notifyH.ExpireSilence)
	// 维护时段：里面新出的问题按计划内的中断记
	maintenanceH := adminHandler.NewMaintenanceWindowHandler(r.service, r.service)
	r.route(mGet, pNotifyManage, "/api/v2/maintenance-windows", maintenanceH.List)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/maintenance-windows", "create", "maintenance_window", maintenanceH.Create)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/maintenance-windows/{id}", "update", "maintenance_window", maintenanceH.Update)
	r.routeAudited(mDelete, pNotifyManage, "/api/v2/maintenance-windows/{id}", "delete", "maintenance_window", maintenanceH.Delete)
}
