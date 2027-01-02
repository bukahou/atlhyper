// Repository 注入
package repo

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/crypto"
)

// 全局密钥环（AI Provider 的 API Key、通知发件与接收人配置的加密）：当前密钥加密，旧密钥只用于解密
var secretsKeyring *crypto.Keyring

// SetEncryptionKeys 设置加密密钥：primary 负责加密，previous 只用于解密（轮换期间旧数据仍能读出，
// 启动时由 RekeyStoredSecrets 改用当前密钥重新加密）。必须在 Init() 之前调用
func SetEncryptionKeys(primary string, previous ...string) error {
	keyring, err := crypto.NewKeyring(primary, previous...)
	if err != nil {
		return err
	}
	secretsKeyring = keyring
	return nil
}

// Option 注入时另外交代的
type Option func(*options)

type options struct {
	open database.OpenUpstreams
	smtp *database.NotifySMTP // 见 WithDeployedNotifySMTP
}

// WithOpenUpstreams 现在开着哪几家外部登录（各自的签发方，一家都没开就不给）：「至少留一个进得来的管理员」照它判。
// 管成员的程序（主控）一定要给；不给 = 当成都开着
func WithOpenUpstreams(issuers ...string) Option {
	return func(o *options) { o.open = database.OpenUpstreams{Known: true, Issuers: issuers} }
}

// Init 注入所有 Repository 到 DB 实例
// 在 database.NewDatabase() 之后调用
func Init(db *database.DB, dialect database.Dialect, more ...Option) {
	var o options
	for _, set := range more {
		set(&o)
	}
	turns := dialect.WriteTurn()
	db.Audit = newAuditRepo(db.Conn, dialect.Audit())
	db.User = newUserRepo(db.Conn, dialect.User(), turns, o.open)
	db.UserIdentity = newUserIdentityRepo(db.Conn, dialect.UserIdentity())
	db.SocialAccount = newSocialAccountRepo(db.Conn, dialect.SocialAccount())
	db.Members = newMemberRepo(db.Conn, dialect, o.open)
	db.LocalAccount = newLocalAccountRepo(db.Conn, dialect.LocalAccount(), turns)
	db.ServiceAccount = newServiceAccountRepo(db.Conn, dialect.ServiceAccount())
	db.APIToken = newAPITokenRepo(db.Conn, dialect.APIToken(), turns)
	db.AuthSessions = newAuthSessionRepo(db.Conn, dialect.AuthSession())
	db.MCPRequests = newMCPRequestRepo(db.Conn, dialect.MCPRequest())
	db.Event = newEventRepo(db.Conn, dialect.Event())
	db.NotifyPolicy = newNotifyPolicyRepo(db.Conn, dialect.NotifyPolicy())
	db.NotifyAlert = newNotifyAlertRepo(db.Conn, dialect.NotifyAlert())
	db.NotifyDelivery = newNotifyDeliveryRepo(db.Conn, dialect.NotifyDelivery())
	db.NotifyReceiver = newNotifyReceiverRepo(db.Conn, dialect.NotifyReceiver())
	db.NotifyRule = newNotifyRuleRepo(db.Conn, dialect.NotifyRule(), turns)
	db.NotifySilence = newNotifySilenceRepo(db.Conn, dialect.NotifySilence())
	db.NotifySMTP = newNotifySMTPRepo(db.Conn, dialect.NotifySMTP())
	if o.smtp != nil {
		db.NotifySMTP = deployedNotifySMTP{settings: *o.smtp}
	}
	db.AccountMail = newAccountMailRepo(db.Conn, dialect.AccountMail(), turns)
	db.NotifyNotice = newNotifyNoticeRepo(db.Conn, dialect.NotifyNotice())
	db.ProbeTarget = newProbeTargetRepo(db.Conn, dialect.ProbeTarget())
	db.ClusterWatch = newClusterWatchRepo(db.Conn, dialect.ClusterWatch())
	db.ProbeOpened = newProbeOpenedRepo(db.Conn, dialect.ProbeOpened())
	db.ProbeAnswered = newProbeOpenedRepo(db.Conn, dialect.ProbeAnswered())
	db.ProbeOutside = newProbeOutsideRepo(db.Conn, dialect.ProbeOutside())
	db.EnvironmentDismissal = newEnvironmentDismissalRepo(db.Conn, dialect.EnvironmentDismissal())
	db.EntryComponents = newEntryComponentRepo(db.Conn, dialect.EntryComponent(), turns)
	db.NotifyDetector = newNotifyDetectorRepo(db.Conn, dialect.NotifyDetector())
	db.MaintenanceWindows = newMaintenanceWindowRepo(db.Conn, dialect.MaintenanceWindow(), turns)
	db.Profile = newProfileRepo(db.Conn, dialect.Profile())
	db.CapacityResult = newCapacityResultRepo(db.Conn, dialect.CapacityResult())
	db.ConformanceReport = newConformanceReportRepo(db.Conn, dialect.ConformanceReport())
	db.HourStats = newHourStatsRepo(db.Conn, dialect.HourStats())
	db.DayStats = newDayStatsRepo(db.Conn, dialect.DayStats())
	db.ErrorGroups = newErrorGroupRepo(db.Conn, dialect.ErrorGroup())
	db.Cluster = newClusterRepo(db.Conn, dialect.Cluster())
	db.Machine = newMachineRepo(db.Conn, dialect.Machine(), turns)
	db.MachineItem = newMachineItemRepo(db.Conn, dialect.MachineItem())
	db.MachineUpdate = newMachineUpdateRepo(db.Conn, dialect.MachineUpdate())
	receipts := planReceipts{plans: dialect.ActionPlan(), commands: dialect.Command(), incidents: dialect.AIOpsIncident(), turns: turns}
	db.Command = newCommandRepo(db.Conn, dialect.Command(), receipts)
	db.Settings = newSettingsRepo(db.Conn, dialect.Settings())
	db.AIConversation = newAIConversationRepo(db.Conn, dialect.AIConversation())
	db.AIMessage = newAIMessageRepo(db.Conn, dialect.AIMessage())
	db.AIKey = newAIKeyRepo(db.Conn, dialect.AIKey(), turns)
	db.AIProvider = newAIProviderRepo(db.Conn, dialect.AIProvider(), dialect.AIKey(), turns)
	db.AIModel = newAIProviderModelRepo(db.Conn, dialect.AIProviderModel())
	db.SLO = newSLORepo(db.Conn, dialect.SLO())

	db.AIRoleBudget = newAIRoleBudgetRepo(db.Conn, dialect.AIRoleBudget())
	db.AIReport = newAIReportRepo(db.Conn, dialect.AIReport())

	db.AIOpsBaseline = newAIOpsBaselineRepo(db.Conn, dialect.AIOpsBaseline())
	db.AIOpsGraph = newAIOpsGraphRepo(db.Conn, dialect.AIOpsGraph())
	db.MemoryTrends = newMemoryTrendRepo(db.Conn, dialect.MemoryTrend())
	db.AIOpsIncident = newAIOpsIncidentRepo(db.Conn, dialect.AIOpsIncident())
	db.ActionPlans = newActionPlanRepo(db.Conn, dialect.ActionPlan(), dialect.Command(), receipts)
	db.IncidentOwners = newIncidentOwnerRepo(db.Conn, dialect.IncidentOwner(), turns, dialect.AIOpsIncident().InsertTimeline)
	db.AIAutonomy = newAIAutonomyRepo(db.Conn, dialect.AIAutonomy())
	db.AlertConditions = newAlertConditionRepo(db.Conn, dialect.AlertCondition())
	db.Postmortems = newPostmortemRepo(db.Conn, dialect.Postmortem())
	db.TracedServiceWorkloads = newTracedServiceWorkloadRepo(db.Conn, dialect.TracedServiceWorkload())
	db.ServiceColors = newServiceColorRepo(db.Conn, dialect.ServiceColor())

	db.GitHubInstall = newGitHubInstallRepo(db.Conn, dialect.GitHubInstall())
	db.CodeRegistrations = newCodeRegistrationRepo(db.Conn, dialect.CodeRegistration())
	db.CodeLocate = newCodeLocateRepo(db.Conn, dialect.CodeLocate())
	db.ChangeEvents = newChangeEventRepo(db.Conn, dialect.ChangeEvent())
	db.NodeBoots = newNodeBootRepo(db.Conn, dialect.NodeBoot())
	db.WorkloadImages = newWorkloadImagesRepo(db.Conn, dialect.WorkloadImages())
	db.NewUsuals = newNewUsualRepo(db.Conn, dialect.NewUsual())
	db.AIToolStats = newAIToolStatsRepo(db.Conn, dialect.AIToolStats())
}
