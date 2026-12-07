// atlhyper_master_v2/database/repo/init.go
// Repository 注入
package repo

import (
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/crypto"
)

// 全局加密器（用于 AI Provider 的 API Key 与通知接收人配置的加密）
var globalEncryptor *crypto.Encryptor

// SetEncryptionSecret 设置加密密钥
// 必须在 Init() 之前调用
func SetEncryptionSecret(secret string) error {
	enc, err := crypto.NewEncryptor(secret)
	if err != nil {
		return err
	}
	globalEncryptor = enc
	return nil
}

// Init 注入所有 Repository 到 DB 实例
// 在 database.NewDatabase() 之后调用
func Init(db *database.DB, dialect database.Dialect) {
	db.Audit = newAuditRepo(db.Conn, dialect.Audit())
	db.User = newUserRepo(db.Conn, dialect.User())
	db.UserIdentity = newUserIdentityRepo(db.Conn, dialect.User(), dialect.UserIdentity())
	db.ServiceAccount = newServiceAccountRepo(db.Conn, dialect.ServiceAccount())
	db.APIToken = newAPITokenRepo(db.Conn, dialect.APIToken())
	db.AuthSessions = newAuthSessionRepo(db.Conn, dialect.AuthSession())
	db.Event = newEventRepo(db.Conn, dialect.Event())
	db.NotifyPolicy = newNotifyPolicyRepo(db.Conn, dialect.NotifyPolicy())
	db.NotifyAlert = newNotifyAlertRepo(db.Conn, dialect.NotifyAlert())
	db.NotifyDelivery = newNotifyDeliveryRepo(db.Conn, dialect.NotifyDelivery())
	db.NotifyReceiver = newNotifyReceiverRepo(db.Conn, dialect.NotifyReceiver())
	db.NotifyRule = newNotifyRuleRepo(db.Conn, dialect.NotifyRule())
	db.NotifySilence = newNotifySilenceRepo(db.Conn, dialect.NotifySilence())
	db.NotifySMTP = newNotifySMTPRepo(db.Conn, dialect.NotifySMTP())
	db.NotifyNotice = newNotifyNoticeRepo(db.Conn, dialect.NotifyNotice())
	db.ProbeTarget = newProbeTargetRepo(db.Conn, dialect.ProbeTarget())
	db.EntryComponents = newEntryComponentRepo(db.Conn, dialect.EntryComponent())
	db.NotifyDetector = newNotifyDetectorRepo(db.Conn, dialect.NotifyDetector())
	db.Profile = newProfileRepo(db.Conn, dialect.Profile())
	db.CapacityResult = newCapacityResultRepo(db.Conn, dialect.CapacityResult())
	db.ErrorGroups = newErrorGroupRepo(db.Conn, dialect.ErrorGroup())
	db.Cluster = newClusterRepo(db.Conn, dialect.Cluster())
	db.Command = newCommandRepo(db.Conn, dialect.Command())
	db.Settings = newSettingsRepo(db.Conn, dialect.Settings())
	db.AIConversation = newAIConversationRepo(db.Conn, dialect.AIConversation())
	db.AIMessage = newAIMessageRepo(db.Conn, dialect.AIMessage())
	db.AIProvider = newAIProviderRepo(db.Conn, dialect.AIProvider())
	db.AIModel = newAIProviderModelRepo(db.Conn, dialect.AIProviderModel())
	db.SLO = newSLORepo(db.Conn, dialect.SLO())

	db.AIRoleBudget = newAIRoleBudgetRepo(db.Conn, dialect.AIRoleBudget())
	db.AIReport = newAIReportRepo(db.Conn, dialect.AIReport())

	db.AIOpsBaseline = newAIOpsBaselineRepo(db.Conn, dialect.AIOpsBaseline())
	db.AIOpsGraph = newAIOpsGraphRepo(db.Conn, dialect.AIOpsGraph())
	db.AIOpsIncident = newAIOpsIncidentRepo(db.Conn, dialect.AIOpsIncident())
	db.AIOpsRiskHistory = newAIOpsRiskHistoryRepo(db.Conn, dialect.AIOpsRiskHistory())
	db.ActionPlans = newActionPlanRepo(db.Conn, dialect.ActionPlan())
	db.IncidentOwners = newIncidentOwnerRepo(db.Conn, dialect.IncidentOwner())
	db.AIAutonomy = newAIAutonomyRepo(db.Conn, dialect.AIAutonomy())
	db.AlertConditions = newAlertConditionRepo(db.Conn, dialect.AlertCondition())
	db.Postmortems = newPostmortemRepo(db.Conn, dialect.Postmortem())
	db.TracedServiceWorkloads = newTracedServiceWorkloadRepo(db.Conn, dialect.TracedServiceWorkload())

	db.GitHubInstall = newGitHubInstallRepo(db.Conn, dialect.GitHubInstall())
	db.RepoConfig = newRepoConfigRepo(db.Conn, dialect.RepoConfig())
	db.RepoServices = newRepoServiceRepo(db.Conn, dialect.RepoService())
	db.ChangeEvents = newChangeEventRepo(db.Conn, dialect.ChangeEvent())
}
