// new_usual.go 「就当新的平时」：人认下「持续变差」的几项 —— 先落库，再让判断按认下的水平走，最后收掉这一起；撤回反过来。
// 认下的在主控重启后从库里放回来
package core

import (
	"context"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

const (
	// newUsualRemembered 已经不算数的，启动时放回多久以内的：差着的那几天还在「前 7 天」里
	newUsualRemembered = (sustained.CompareDays + 1) * 24 * time.Hour
	// requestsPerSecondMetric 请求量和平时不一样：本身不是问题，不拦着认
	requestsPerSecondMetric = "apm_rps"
)

// newUsuals 认下的几项的读写，与判断能不能认要用的
type newUsuals struct {
	repo   database.NewUsualRepository // nil = 没接上，不能认
	loaded bool                        // 启动时放回过了（恢复会重试）

	mu sync.Mutex
	// rounds 各集群一把：认、撤回与处理一份快照不同时走
	rounds map[string]*sync.Mutex
	// signals 上一轮各服务上有哪几种信号：集群 → 主体键 → 指标名
	signals map[string]map[string][]string
	// unsaved 自己不算数了、还没写进库的
	unsaved map[string][]sustained.Ended
}

// round 拿着这个集群的锁，返回放开它的函数
func (n *newUsuals) round(clusterID string) (release func()) {
	n.mu.Lock()
	lock := n.rounds[clusterID]
	if lock == nil {
		if n.rounds == nil {
			n.rounds = map[string]*sync.Mutex{}
		}
		lock = &sync.Mutex{}
		n.rounds[clusterID] = lock
	}
	n.mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

// noteSignals 记下这一轮各服务上的信号
func (n *newUsuals) noteSignals(clusterID string, subjectRisks map[string]*aiops.SubjectRisk) {
	now := map[string][]string{}
	for key, sr := range subjectRisks {
		if aiops.ExtractEntityType(key) != "service" {
			continue
		}
		for _, m := range sr.Members {
			for _, s := range m.Signals {
				now[key] = append(now[key], s.Metric)
			}
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.signals == nil {
		n.signals = map[string]map[string][]string{}
	}
	n.signals[clusterID] = now
}

// others 这个服务上除了 items 说的几种，还有哪几种问题（与证据的信号类型同一套）
func (n *newUsuals) others(clusterID, subjectKey string, items []aiops.NewUsualItem) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []string
	for _, metric := range n.signals[clusterID][subjectKey] {
		kind := incident.SignalOf(metric)
		if metric == requestsPerSecondMetric || slices.Contains(out, kind) ||
			slices.ContainsFunc(items, func(i aiops.NewUsualItem) bool { return incident.SignalOf(i.Metric) == kind }) {
			continue
		}
		out = append(out, kind)
	}
	slices.Sort(out)
	return out
}

// newUsualOffer 一起进行中的事件现在能不能认；不是「持续变差」的为 nil
func (e *engine) newUsualOffer(clusterID, subjectKey string) (*aiops.IncidentNewUsual, []sustained.Finding) {
	if e.newUsuals.repo == nil {
		return nil, nil
	}
	found := e.sustained.Current(clusterID, subjectKey, e.clockNow())
	items := make([]aiops.NewUsualItem, len(found))
	for i, f := range found {
		items[i] = aiops.NewUsualItem{EntityKey: f.Entity, Metric: f.Kind.Metric(), Usual: f.Usual}
	}
	return aiops.OfferNewUsual(items, e.newUsuals.others(clusterID, subjectKey, items), e.clockNow()), found
}

// withNewUsual 事件详情补上「就当新的平时」一栏：进行中的看能不能认，结束了的看认过没有
func (e *engine) withNewUsual(ctx context.Context, d *aiops.IncidentDetail) error {
	if e.newUsuals.repo == nil {
		return nil
	}
	if d.State == aiops.StateWarning || d.State == aiops.StateIncident {
		d.NewUsual, _ = e.newUsualOffer(d.ClusterID, d.Subject)
		return nil
	}
	if !aiops.ClosedAsNewUsual(d.CloseReason) {
		return nil
	}
	rows, err := e.newUsualsOf(ctx, d.ID)
	if err != nil {
		return err
	}
	d.NewUsual = aiops.ViewOfNewUsual(rows)
	return nil
}

func (e *engine) newUsualsOf(ctx context.Context, incidentID string) ([]aiops.NewUsual, error) {
	rows, err := e.newUsuals.repo.ListByIncident(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	return newUsualsFrom(rows), nil
}

// AcceptNewUsual 见 aiops.Engine
func (e *engine) AcceptNewUsual(ctx context.Context, incidentID, by string, seen []aiops.NewUsualKey) error {
	if e.newUsuals.repo == nil || e.sm == nil {
		return aiops.ErrNewUsualNothing
	}
	clusterID, _, ok := e.sm.LiveIncident(incidentID)
	if !ok {
		return e.notLive(ctx, incidentID)
	}
	defer e.newUsuals.round(clusterID)()
	_, subjectKey, ok := e.sm.LiveIncident(incidentID) // 等锁的时候可能刚好结束
	if !ok {
		return aiops.ErrNewUsualNotLive
	}
	offer, found := e.newUsualOffer(clusterID, subjectKey)
	switch {
	case offer == nil:
		return aiops.ErrNewUsualNothing
	case offer.Status == aiops.NewUsualStatusWaiting:
		return aiops.ErrNewUsualNotYet
	case offer.Status == aiops.NewUsualStatusBlocked:
		return aiops.ErrNewUsualOthers
	case !aiops.SeenAll(offer.Items, seen):
		return aiops.ErrNewUsualChanged
	}
	now := e.clockNow()
	stored := make([]*database.NewUsual, len(found))
	for i, f := range found {
		numbers := f.Usual
		stored[i] = &database.NewUsual{ClusterID: clusterID, ServiceKey: f.Service, EntityKey: f.Entity, Metric: f.Kind.Metric(), IncidentID: incidentID,
			Numbers: numbers.JSON(), P99Ms: f.P99Ms, AcceptedBy: by, AcceptedAt: now}
	}
	if err := e.newUsuals.repo.Add(ctx, stored); err != nil {
		return err
	}
	e.sustained.Accept(newUsualsFrom(stored))
	if e.stateManager != nil {
		for _, f := range found {
			e.stateManager.KeepLearned(clusterID, f.Service)
			e.stateManager.KeepLearned(clusterID, f.Entity)
		}
	}
	e.sm.CloseNewUsual(e.background(), clusterID, incidentID, &aiops.NewUsualDetail{Actor: by, Items: offer.Items})
	return nil
}

// notLive 不在进行中的，分清是没有这一起，还是已经结束了
func (e *engine) notLive(ctx context.Context, incidentID string) error {
	d, err := e.incidentStore.GetIncident(ctx, incidentID)
	if err != nil {
		return err
	}
	if d == nil {
		return model.ErrIncidentNotFound
	}
	return aiops.ErrNewUsualNotLive
}

// UndoNewUsual 见 aiops.Engine
func (e *engine) UndoNewUsual(ctx context.Context, incidentID, by string) error {
	if e.newUsuals.repo == nil {
		return aiops.ErrNewUsualNotInForce
	}
	rows, err := e.newUsualsOf(ctx, incidentID)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		d, err := e.incidentStore.GetIncident(ctx, incidentID)
		if err == nil && d == nil {
			err = model.ErrIncidentNotFound
		}
		if err == nil {
			err = aiops.ErrNewUsualNotInForce
		}
		return err
	}
	defer e.newUsuals.round(rows[0].ClusterID)()
	if rows, err = e.newUsualsOf(ctx, incidentID); err != nil { // 等锁的时候可能刚好自己不算数了
		return err
	}
	var ids []int64
	what := &aiops.NewUsualDetail{Actor: by}
	for i := range rows {
		if rows[i].InForce() {
			ids, what.Items = append(ids, rows[i].ID), append(what.Items, rows[i].ItemOf())
		}
	}
	if len(ids) == 0 {
		return aiops.ErrNewUsualNotInForce
	}
	if e.sustained.BuiltOn(rows[0].ClusterID, ids) {
		return aiops.ErrNewUsualBuiltOn
	}
	now := e.clockNow()
	if err := e.newUsuals.repo.End(ctx, ids, now, aiops.NewUsualUndone, by); err != nil {
		return err
	}
	e.sustained.Undo(rows[0].ClusterID, ids)
	e.incidentStore.NoteNewUsualUndone(e.background(), incidentID, rows[0].EntityKey, now, what)
	return nil
}

// background 写事件用的 ctx：跟着引擎走，不跟着这一次请求走
func (e *engine) background() context.Context {
	if e.bgCtx != nil {
		return e.bgCtx
	}
	return context.Background()
}

// saveEndedUsuals 把自己不算数了的写进库；没写成的留着，下一轮再写
func (e *engine) saveEndedUsuals(clusterID string) {
	ended := append(e.newUsuals.unsaved[clusterID], e.sustained.TakeEnded(clusterID)...)
	if len(ended) == 0 || e.newUsuals.repo == nil {
		return
	}
	var left []sustained.Ended
	for _, one := range ended {
		if err := e.newUsuals.repo.End(e.background(), []int64{one.ID}, one.At, one.Reason, ""); err != nil {
			log.Warn("认下的新的平时不算数了，没写进库，下一轮再写", "cluster", clusterID, "id", one.ID, "reason", one.Reason, "err", err)
			left = append(left, one)
			continue
		}
		log.Info("认下的新的平时不算数了", "cluster", clusterID, "id", one.ID, "reason", one.Reason)
	}
	if e.newUsuals.unsaved == nil {
		e.newUsuals.unsaved = map[string][]sustained.Ended{}
	}
	e.newUsuals.unsaved[clusterID] = left
}

// loadNewUsuals 启动时把认下的放回来；要在恢复进行中的事件之前
func (e *engine) loadNewUsuals(ctx context.Context) error {
	n := &e.newUsuals
	if n.repo == nil || n.loaded {
		return nil
	}
	rows, err := n.repo.ListSince(ctx, e.clockNow().Add(-newUsualRemembered))
	if err != nil {
		return err
	}
	e.sustained.LoadAccepted(newUsualsFrom(rows))
	n.loaded = true
	return nil
}

func newUsualsFrom(rows []*database.NewUsual) []aiops.NewUsual {
	out := make([]aiops.NewUsual, 0, len(rows))
	for _, r := range rows {
		one := aiops.NewUsual{ID: r.ID, ClusterID: r.ClusterID, ServiceKey: r.ServiceKey, EntityKey: r.EntityKey, Metric: r.Metric, IncidentID: r.IncidentID,
			P99Ms: r.P99Ms, AcceptedBy: r.AcceptedBy, AcceptedAt: r.AcceptedAt, EndReason: r.EndReason, EndedBy: r.EndedBy}
		if numbers := aiops.ParseWorseThanUsual(r.Numbers); numbers != nil {
			one.Numbers = *numbers
		}
		if r.EndedAt != nil {
			one.EndedAt = *r.EndedAt
		}
		out = append(out, one)
	}
	return out
}
