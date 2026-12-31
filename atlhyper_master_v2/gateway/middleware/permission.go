// atlhyper_master_v2/gateway/middleware/permission.go
// 权限表：角色等级 → 权限集合（唯一权限源）
//
// 分档判据：
//   - 0 访客 = 成员：只含集群状态与形状
//   - 1 Viewer：内容级数据（可能带业务数据 / 个人信息）
//   - 2 Operator：写操作，与可能带凭据的内容（容器日志、ConfigMap）
//   - 3 Admin：系统配置与凭据本身（Secret 的内容）
package middleware

// Permission 接口所需的能力，形如 "<领域>.<动作>"
type Permission string

const (
	// ---------- 0 级：集群状态与形状 ----------
	PermClusterRead    Permission = "cluster.read"     // 概览、资源列表 / 详情（env 字面值裁剪）
	PermEventsRead     Permission = "events.read"      // 事件
	PermMetricsRead    Permission = "metrics.read"     // 节点指标、硬件
	PermSLORead        Permission = "slo.read"         // SLO
	PermAPMSummaryRead Permission = "apm.summary.read" // APM 聚合：服务、统计、拓扑、操作
	PermLogsStatsRead  Permission = "logs.stats.read"  // 日志计数：概要、直方图
	PermAIOpsRead      Permission = "aiops.read"       // 依赖图、基线、风险、事件

	// ---------- 1 级：内容级数据 ----------
	PermWorkloadEnvRead  Permission = "workload.env.read"  // 资源详情中的 env 字面值
	PermLogsRead         Permission = "logs.read"          // 日志正文
	PermTracesRead       Permission = "traces.read"        // 链路列表 / 详情 / 属性相关性
	PermCommandsRead     Permission = "commands.read"      // 指令历史与状态
	PermGitHubStatusRead Permission = "github.status.read" // GitHub 连接状态
	PermAIChat           Permission = "ai.chat"            // AI 对话（有 LLM 成本）
	PermProfilesRead     Permission = "profiles.read"      // 剖析结果（调用栈里的函数名与代码结构）
	PermProgramsRead     Permission = "programs.read"      // 节点与机器上每个程序用了多少（程序、脚本、服务的名字）
	PermCodeRead         Permission = "code.read"          // 代码改动：发布带进来的提交（提交说明与作者）
	// PermCapacityRefresh 容量页手动重算一项预测：经 Agent 查 ClickHouse、改写算好的结果，不改集群（不记审计）
	PermCapacityRefresh Permission = "capacity.refresh"
	// PermAIConversationDelete 删除自己的 AI 对话（只能删自己的，由服务层核对归属；记审计：谁、对话编号、时间）
	PermAIConversationDelete Permission = "ai.conversation.delete"

	// ---------- 2 级：写操作，与可能带凭据的内容 ----------
	PermSecretRead     Permission = "secret.read"     // Secret 列表 / 详情（键名、谁在用）、ConfigMap 内容（ConfigMap 详情只有键名与谁在用，属 cluster.read）
	PermPodLogsRead    Permission = "pod.logs.read"   // Pod 容器日志
	PermClusterOperate Permission = "cluster.operate" // 指令下发、重启、扩缩容、改镜像、cordon
	PermAuditRead      Permission = "audit.read"      // 审计日志
	PermNotifyManage   Permission = "notify.manage"   // 通知设置：策略、告警、送达记录、接收人、规则、静默（读 + 写）；发件服务器只能看
	PermSLOManage      Permission = "slo.manage"      // SLO 目标写入（运维配置，与通知渠道同档）
	PermAIAnalyze      Permission = "ai.analyze"      // AIOps AI 总结 / 建议 / 报告 / 深度分析
	PermIncidentManage Permission = "incident.manage" // 事件的认领、转交、放手（与复盘）
	// PermGenAIContentRead 服务调大模型时采集的提示词和回答（可能带业务数据与个人信息；每次查看都记审计）
	PermGenAIContentRead Permission = "genai.content.read"
	PermAISettingsRead   Permission = "ai.settings.read" // AI 配置查看

	// ---------- 3 级：系统配置与凭据 ----------
	PermSecretContentRead Permission = "secret.content.read" // Secret 的内容
	PermUserManage        Permission = "user.manage"         // 用户管理（唯一的提权入口）
	// PermMailManage 改发件服务器：登录的验证码也从它寄，能换它就能收下任何人的码、设他的密码，所以与成员管理同一级
	PermMailManage      Permission = "mail.manage"
	PermAISettingsWrite Permission = "ai.settings.write" // AI 配置写入
	PermGitHubManage    Permission = "github.manage"     // GitHub 连接与仓库
	PermClustersManage  Permission = "clusters.manage"   // 集群注册表：登记、改名、签发 Agent 令牌、删除登记
)

// levelGrants 每一级新增的权限（高级自动继承低级，见 PermissionsFor）
var levelGrants = map[int][]Permission{
	RoleMember: {
		PermClusterRead, PermEventsRead, PermMetricsRead, PermSLORead,
		PermAPMSummaryRead, PermLogsStatsRead, PermAIOpsRead,
	},
	RoleViewer: {
		PermWorkloadEnvRead, PermLogsRead, PermTracesRead, PermCommandsRead,
		PermGitHubStatusRead, PermAIChat, PermProfilesRead, PermProgramsRead, PermCodeRead, PermCapacityRefresh,
		PermAIConversationDelete,
	},
	RoleOperator: {
		PermSecretRead, PermPodLogsRead, PermClusterOperate, PermAuditRead,
		PermNotifyManage, PermSLOManage, PermAIAnalyze, PermAISettingsRead, PermIncidentManage,
		PermGenAIContentRead,
	},
	RoleAdmin: {
		PermSecretContentRead, PermUserManage, PermMailManage, PermAISettingsWrite, PermGitHubManage, PermClustersManage,
	},
}

// RoleLevels 全部角色等级，从低到高
func RoleLevels() []int {
	levels := make([]int, 0, RoleAdmin-RoleMember+1)
	for l := RoleMember; l <= RoleAdmin; l++ {
		levels = append(levels, l)
	}
	return levels
}

// PermissionsFor 返回某一级拥有的全部权限（越界 level 返回空）
func PermissionsFor(level int) []Permission {
	if level < RoleMember || level > RoleAdmin {
		return []Permission{}
	}
	perms := []Permission{}
	for l := RoleMember; l <= level; l++ {
		perms = append(perms, levelGrants[l]...)
	}
	return perms
}

// Allowed 判断某一级是否拥有权限
func Allowed(level int, perm Permission) bool {
	for _, p := range PermissionsFor(level) {
		if p == perm {
			return true
		}
	}
	return false
}

// MinLevelFor 返回授予该权限的最低等级；未登记的权限返回 -1
func MinLevelFor(perm Permission) int {
	for l := RoleMember; l <= RoleAdmin; l++ {
		for _, p := range levelGrants[l] {
			if p == perm {
				return l
			}
		}
	}
	return -1
}

// PermissionGrant 一条权限及授予它的最低等级
type PermissionGrant struct {
	Permission Permission
	MinLevel   int
}

// PermissionTable 返回完整权限表（按授予等级、再按声明顺序）；角色说明页据此渲染，⛔ 前端不另写一份
func PermissionTable() []PermissionGrant {
	table := []PermissionGrant{}
	for l := RoleMember; l <= RoleAdmin; l++ {
		for _, p := range levelGrants[l] {
			table = append(table, PermissionGrant{Permission: p, MinLevel: l})
		}
	}
	return table
}
