// 一组的代表有了深度分析的结论之后又有组员加入：给代表自动重查一次（上下文带上整组），每组最多一次；
// 深度分析的模式、定时窗口、严重度、额度与备用提供商照自动带出深度分析的规则，24 小时内的自动调查次数到了也不查。
// 没有自动重查的（用过一次、被挡住），调查结果里标「之后又有几起加入，结论可能过时」（查询层按时间算，不在这里记）
package investigation

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

// regroupOnce 这次运行里已经为哪些组自动重查过（库里的报告与时间线里没查完的记录是另一道：重启后靠它们认）
type regroupOnce struct {
	mu   sync.Mutex
	done map[string]bool
}

// claim 这一组还没重查过就记下并返回真
func (r *regroupOnce) claim(groupID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done == nil {
		r.done = map[string]bool{}
	}
	if r.done[groupID] {
		return false
	}
	r.done[groupID] = true
	return true
}

// OnCoGroupMember 引擎发来的组员变化：新组员加入（不是代表、不是关闭、不是启动时放回的）时看要不要给代表重查一次
func (e *Enricher) OnCoGroupMember(m aiops.IncidentCoGroupMember) {
	if m.Closed || m.Restored || m.IncidentID == m.GroupID || e.bgTrigger == nil {
		return
	}
	if !e.beginRun() {
		return // 主控正在停止
	}
	go func() {
		defer e.life.runs.Done()
		e.reinvestigateOnRegroup(m.GroupID)
	}()
}

// regroupFailedBefore 代表的时间线里已有一次没查完的自动重查（重启后也算这一组用过）；读不到时不算（只留日志）
func (e *Enricher) regroupFailedBefore(ctx context.Context, groupID string) bool {
	failures, err := e.failuresOf(ctx, groupID)
	if err != nil {
		log.Warn("读代表没查完的调查失败，照常判断要不要重查", "group", groupID, "err", err)
		return false
	}
	for _, f := range failures {
		if f.Trigger == aiops.TriggerAutoRegroup {
			return true
		}
	}
	return false
}

// reinvestigateOnRegroup 代表已有深度分析的结论、这一组还没自动重查过：照自动带出深度分析的规则重查一次。
// 代表还没有结论时不用（它的调查进行时读的就是整组）
func (e *Enricher) reinvestigateOnRegroup(groupID string) {
	if e.bgTrigger == nil || e.sources.ReportRepo == nil {
		return
	}
	if root := e.linkedRoot(groupID); root != "" {
		log.Info("代表归到了源头下，调查见源头，不为组员加入重查", "group", groupID, "root", root)
		return
	}
	ctx, cancel := context.WithTimeout(e.lifetime(), recordTimeout)
	defer cancel()
	if !e.autoModelAllowed(ctx, groupID) {
		return // 0 档：不占「这一组已重查过」，回到 1 档以上后组员再加入时照常重查
	}
	reports, err := e.sources.ReportRepo.ListByIncident(ctx, groupID)
	if err != nil {
		log.Warn("读代表的调查报告失败，这次不自动重查", "group", groupID, "err", err)
		return
	}
	concluded := false
	for _, r := range reports {
		if r.Role != "analysis" {
			continue
		}
		concluded = true
		if r.Trigger == aiops.TriggerAutoRegroup {
			return // 这一组已自动重查过
		}
	}
	if !concluded || e.regroupFailedBefore(ctx, groupID) {
		return
	}
	if n := recentRuns(time.Now(), autoRunsOf(reports)); n >= model.AutoInvestigationsPerDay {
		log.Info("组员加入，但代表 24 小时内自动调查次数已满，不自动重查", "group", groupID, "runs24h", n)
		return
	}
	rep, err := e.sources.IncidentRepo.GetByID(ctx, groupID)
	if err != nil || rep == nil {
		log.Warn("读代表失败，这次不自动重查", "group", groupID, "err", err)
		return
	}
	if !e.regroup.claim(groupID) {
		return
	}
	sev := rep.Severity
	if rows, err := e.sources.IncidentRepo.ListCoGroup(ctx, groupID); err == nil && len(rows) >= model.ReplicaGroupHighAtIncidents {
		if kind, _ := incident.CoGroupKindOf(rows); kind == model.CoGroupKindReplicas && !severity.AtLeast(sev, "high") {
			sev = "high" // 与通知里组的严重度同一条规则
		}
	}
	if e.skipTestTool(ctx, groupID) {
		return
	}
	if e.bgTrigger.maybeTriggerAnalysisAs(triggerEvent{IncidentID: groupID, Severity: sev}, aiops.TriggerAutoRegroup) {
		log.Info("组员加入：代表自动重查一次", "group", groupID)
	}
}
