package changes

import (
	"context"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// 变更的来源：谁做的（与规格里的 ChangeOrigin 一致）。按结构化的依据判，判不准时为 OriginUnknown。
// 以后加来源（如故障注入实验）只加一个取值与它的判据
const (
	OriginAtlHyper = "atlhyper" // AtlHyper 下发的操作（指令、方案），或在 AtlHyper 里改的设置
	OriginArgoCD   = "argocd"   // Argo CD 同步
	OriginRestart  = "restart"  // 滚动重启（Pod 模板里只有重启注解变了），不是 AtlHyper 做的
	OriginHPA      = "hpa"      // HPA 自动伸缩
	OriginManual   = "manual"   // 手动：kubectl 等交互式客户端
	OriginSchedule = "schedule" // 定时任务按时起的 Job、它跑完
	OriginUnknown  = "unknown"  // 认不出
	// OriginNone 作业的开始与结束不是「谁改了什么」：既不是定时任务起的、也认不出是手动建的，不写来源（不在筛选里）
	OriginNone = "none"
)

// Origins 全部取值（筛选校验用）
var Origins = []string{OriginAtlHyper, OriginArgoCD, OriginRestart, OriginHPA, OriginManual, OriginSchedule, OriginUnknown}

// fieldTimeSlack 拿 API Server 记的时刻（managedFields、HPA、Argo 的同步）与快照时刻比时两头各放的余量：
// 两边时钟、采集先后与秒精度都有出入
const fieldTimeSlack = 30 * time.Second

// commandLead 指令在前一份快照之前多久下发的仍可能落在这一段里（下发到 Agent 执行之间的等待）
const commandLead = time.Minute

// 字段管理者（managedFields 的 manager，客户端自己写的标识）→ 来源。只认下面登记过的，其余不猜
var (
	atlhyperManagers = map[string]bool{"atlhyper-agent": true}
	argoManagers     = map[string]bool{"argocd-controller": true, "argocd-application-controller": true}
	// kubectl 各子命令写的管理者名；k9s 是交互式的终端客户端
	manualManagers = map[string]bool{
		"kubectl": true, "kubectl-client-side-apply": true, "kubectl-edit": true, "kubectl-rollout": true,
		"kubectl-scale": true, "kubectl-patch": true, "kubectl-set": true, "kubectl-label": true,
		"kubectl-annotate": true, "kubectl-replace": true, "kubectl-create": true, "kubectl-autoscale": true,
		"k9s": true,
	}
	// 控制器自己写的（副本数由 HPA 经 scale 子资源改），不当成「谁改的」的线索
	controllerManagers = map[string]bool{"kube-controller-manager": true, "kube-scheduler": true, "kubelet": true}
)

// commandActionsFor 哪些 AtlHyper 写指令会造成这种变更
var commandActionsFor = map[string][]string{
	KindRollout:        {command.ActionRestart, command.ActionUpdateImage, command.ActionSetResources},
	KindScale:          {command.ActionScale},
	KindNodeCordoned:   {command.ActionCordon},
	KindNodeUncordoned: {command.ActionUncordon},
}

// CommandFinder 按对象与时间找 AtlHyper 下发的写指令（database.CommandHistoryRepository 满足）
type CommandFinder interface {
	List(ctx context.Context, opts database.CommandQueryOpts) ([]*database.CommandHistory, error)
}

// objectTrace 一个对象上「谁改过它」的线索：字段管理者、归哪个 Argo 应用管（只留名字与同步记录）
type objectTrace struct {
	managers []cluster.FieldManager
	argo     *cluster.ArgoApp
	// argoKnown 快照里有这个应用（Agent 读得到应用）；false 时只有名字
	argoKnown bool
}

func newObjectTrace(snap *cluster.ClusterSnapshot, annotations, labels map[string]string, managers []cluster.FieldManager) objectTrace {
	tr := objectTrace{managers: managers}
	if app, known := snap.ArgoOwner(annotations, labels); app != nil {
		tr.argo = &cluster.ArgoApp{Namespace: app.Namespace, Name: app.Name, Syncs: app.Syncs}
		tr.argoKnown = known
	}
	return tr
}

// originInput 判一条变更来源要的东西
type originInput struct {
	change
	since, until time.Time // 前一份真正看到它的时刻、这一份的时刻
	trace        objectTrace
	restartOnly  bool // 发布：Pod 模板里只有重启注解变了
}

// origin 判一条变更的来源，写进 change（origin、actor、commandID 与详情里的依据）。
// 依次：AtlHyper 下发的指令（按对象、动作与时间对上）→ 字段管理者是 AtlHyper → Argo 同步（对象归的应用在这段时间同步过，
// 或字段管理者是 Argo）→ HPA → 只改了重启注解 → 字段管理者是 kubectl 等 → 定时任务 → 认不出
func (r *ChangeRecorder) origin(ctx context.Context, clusterID string, in originInput) change {
	c := in.change
	if isJobRun(c.kind) {
		return jobRunOrigin(c)
	}
	from, to := in.since.Add(-fieldTimeSlack), in.until.Add(fieldTimeSlack)
	recent := recentManagers(in.trace.managers, from, to)

	if cmd := r.findCommand(ctx, clusterID, c, in.since, in.until); cmd != nil {
		c.origin, c.commandID = OriginAtlHyper, cmd.CommandID
		c.detail["commandId"], c.detail["action"] = cmd.CommandID, cmd.Action
		return c
	}
	if hasAny(recent, atlhyperManagers) {
		c.origin = OriginAtlHyper
		return c
	}
	if app := in.trace.argo; app != nil {
		if s := app.SyncDuring(in.since, in.until, fieldTimeSlack); s != nil || hasAny(recent, argoManagers) {
			c.origin = OriginArgoCD
			c.detail["argoApp"] = app.Name
			if s != nil {
				if s.Revision != "" {
					c.detail["argoRevision"] = shortRevision(s.Revision)
				}
				c.detail["argoAutomated"] = s.Automated
				c.actor = s.InitiatedBy
			}
			return c
		}
	} else if hasAny(recent, argoManagers) {
		c.origin = OriginArgoCD
		return c
	}
	if c.kind == KindScale && c.detail["scaledBy"] == ScaledByHPA {
		c.origin = OriginHPA
		return c
	}
	manual := firstOf(recent, manualManagers)
	if in.restartOnly {
		c.origin = OriginRestart
		if manual != "" {
			c.detail["client"] = manual
		}
		return c
	}
	if manual != "" {
		c.origin = OriginManual
		c.detail["client"] = manual
		return c
	}
	c.origin = OriginUnknown
	if others := otherClients(recent); len(others) > 0 {
		c.detail["clients"] = others
	}
	return c
}

// isJobRun 作业的开始与结束（不是改了什么对象）
func isJobRun(kind string) bool { return kind == KindCronJobStarted || kind == KindJobFinished }

// jobRunOrigin 作业是谁起的：Job 上有 kubectl 等交互式客户端（建它的人）→ 手动（客户端）；定时任务起的 → 定时任务；
// 都认不出 → 不写来源（作业的开始与结束不是「谁改了什么」，⛔ 不写「认不出是谁改的」）
func jobRunOrigin(c change) change {
	switch {
	case c.jobClient != "":
		c.origin = OriginManual
		c.detail["client"] = c.jobClient
	case c.cron:
		c.origin = OriginSchedule
	default:
		c.origin = OriginNone
	}
	return c
}

// findCommand 这段时间里对这个对象下发、动作对得上、没有失败的 AtlHyper 写指令（最晚的一条）；没有或查不了时为 nil
func (r *ChangeRecorder) findCommand(ctx context.Context, clusterID string, c change, since, until time.Time) *database.CommandHistory {
	actions := commandActionsFor[c.kind]
	if r.commands == nil || len(actions) == 0 {
		return nil
	}
	ns, kind, name := aiops.SplitEntityKey(c.entityKey)
	rows, err := r.commands.List(ctx, database.CommandQueryOpts{
		ClusterID: clusterID, Actions: actions, TargetKind: kind, TargetNamespace: ns, TargetName: name,
		Since: since.Add(-commandLead), Until: until.Add(fieldTimeSlack), Limit: 5,
	})
	if err != nil {
		log.Warn("查 AtlHyper 下发的指令失败，这条变更不认来源", "cluster", clusterID, "entity", c.entityKey, "err", err)
		return nil
	}
	for _, row := range rows {
		if row.Status != command.StatusFailed && row.Status != command.StatusTimeout {
			return row
		}
	}
	return nil
}

// recentManagers 在 [from, to] 里改过对象的字段管理者（去重）
func recentManagers(managers []cluster.FieldManager, from, to time.Time) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range managers {
		if m.Time == nil || m.Time.Before(from) || m.Time.After(to) || seen[m.Manager] {
			continue
		}
		seen[m.Manager] = true
		out = append(out, m.Manager)
	}
	sort.Strings(out)
	return out
}

// manualClientOf 字段管理者里登记过的交互式客户端（不论时刻）；没有为空
func manualClientOf(managers []cluster.FieldManager) string {
	names := make([]string, 0, len(managers))
	for _, m := range managers {
		names = append(names, m.Manager)
	}
	sort.Strings(names)
	return firstOf(names, manualManagers)
}

func hasAny(names []string, set map[string]bool) bool { return firstOf(names, set) != "" }

func firstOf(names []string, set map[string]bool) string {
	for _, n := range names {
		if set[n] {
			return n
		}
	}
	return ""
}

// otherClients 改过它、但不在任何一张登记表里的管理者（认不出时原样给出，供人判断）
func otherClients(names []string) []string {
	var out []string
	for _, n := range names {
		if !atlhyperManagers[n] && !argoManagers[n] && !manualManagers[n] && !controllerManagers[n] {
			out = append(out, n)
		}
	}
	return out
}

// shortRevision 提交号取前 7 位（与页面上提交号的写法一致）；不是十六进制的提交号（分支名、Helm 版本）原样
func shortRevision(rev string) string {
	if len(rev) >= 40 && strings.Trim(rev, "0123456789abcdef") == "" {
		return rev[:7]
	}
	return rev
}

// LegacyOrigin 早于记来源的记录：按详情里已有的依据补（HPA、定时任务）；Job 跑完的不写来源；其余认不出
func LegacyOrigin(kind string, detail map[string]any) string {
	switch {
	case kind == KindScale && detail["scaledBy"] == ScaledByHPA:
		return OriginHPA
	case kind == KindCronJobStarted:
		return OriginSchedule
	case kind == KindJobFinished:
		return OriginNone
	}
	return OriginUnknown
}
