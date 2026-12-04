package alertcond

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

const (
	tickEvery   = 30 * time.Second
	tickTimeout = 20 * time.Second
)

// Start 从没关闭的条件事件恢复进度，然后每 30 秒判一次
func (s *Service) Start() {
	s.restore()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		t := time.NewTicker(tickEvery)
		defer t.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
				s.tick()
			}
		}
	}()
}

// Stop 停止判断，等这一轮结束
func (s *Service) Stop() {
	s.cancel()
	s.wg.Wait()
}

// restore 先接着库里存的判断进度（过线计时、开的或并进的事件、恢复观察）；
// 没存进度的、由条件开立且没关闭的事件（存进度之前开的）再按事件状态接着管，恢复观察从现在起计
func (s *Service) restore() {
	ctx, cancel := context.WithTimeout(s.ctx, tickTimeout)
	defer cancel()
	progress, err := s.repo.ListProgress(ctx)
	if err != nil {
		log.Warn("读告警条件的判断进度失败，只按没关闭的事件恢复", "err", err)
	}
	incidents, _, err := s.sink.GetIncidents(ctx, aiops.IncidentQueryOpts{})
	if err != nil {
		log.Warn("读没关闭的事件失败，条件事件没有恢复", "err", err)
		return
	}
	open := make(map[string]*aiops.Incident, len(incidents))
	for _, inc := range incidents {
		if inc.ResolvedAt == nil && inc.State != aiops.StateStable {
			open[inc.ID] = inc
		}
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range progress {
		if st, ok := stateFromProgress(p, now, open); ok {
			s.states[p.ConditionID] = st
		}
	}
	fromProgress := len(s.states)
	for _, inc := range incidents {
		if inc.Source != database.IncidentSourceCondition || inc.ConditionID == "" || open[inc.ID] == nil {
			continue
		}
		if _, ok := s.states[inc.ConditionID]; ok {
			continue // 已按存的进度接上，或列表按开始时间倒序、同一条件只接最新的那起
		}
		st := &condState{clusterID: inc.ClusterID, phase: phaseFiring, incidentID: inc.ID, recurrence: inc.Recurrence,
			occurrences: []time.Time{inc.StartedAt}, subject: inc.Subject, rootCause: inc.RootCause, clearSince: now, severity: inc.Severity}
		if inc.State == aiops.StateRecovery {
			st.phase, st.recovering = phaseRecovering, now
		}
		s.states[inc.ConditionID] = st
	}
	log.Info("告警条件的进度已恢复", "fromProgress", fromProgress, "fromIncidents", len(s.states)-fromProgress)
}

// tick 判一轮：启用的条件 + 还有进度的条件（停用、删掉的按回到线内处理）
func (s *Service) tick() {
	ctx, cancel := context.WithTimeout(s.ctx, tickTimeout)
	defer cancel()
	rows, err := s.repo.List(ctx, "")
	if err != nil {
		log.Warn("读告警条件失败，这一轮不判", "err", err)
		return
	}
	conds := make(map[string]*model.AlertCondition, len(rows))
	for _, r := range rows {
		c, err := toModel(r)
		if err != nil {
			log.Warn("告警条件读不出来，跳过", "id", r.ID, "err", err)
			continue
		}
		conds[c.ID] = c
	}
	views := s.newViews(ctx)
	hosts := s.openIncidentsBySubject(ctx)
	now := s.now()

	var out []emit
	var progress []*database.AlertConditionProgress
	s.mu.Lock()
	ids := make(map[string]bool, len(conds)+len(s.states))
	for id, c := range conds {
		if c.Enabled {
			ids[id] = true
		}
	}
	for id := range s.states {
		ids[id] = true
	}
	for id := range ids {
		c := conds[id]
		st := s.states[id]
		if st == nil {
			st = &condState{clusterID: c.ClusterID}
			s.states[id] = st
		}
		var v verdict
		if c != nil && c.Enabled {
			v = views.verdict(c)
		}
		st.remember(id, c, v)
		emits, drop := st.step(now, c, v, st.trigger, hosts.lookup(st.clusterID, id))
		out = append(out, emits...)
		if drop {
			delete(s.states, id)
			continue
		}
		progress = append(progress, st.toProgress(id, now))
	}
	s.mu.Unlock()

	// 落库与通知在锁外做：订阅者可能较慢
	for _, e := range out {
		s.sink.RecordExternalTransition(ctx, e.transition, e.risk)
	}
	s.saveProgress(ctx, progress)
}

// openHosts 进行中的事件按（集群, 对象）
type openHosts map[string]*aiops.Incident

func hostKey(clusterID, subject string) string { return clusterID + "\x00" + subject }

// lookup 给一条条件用的查找：同一对象正在进行（预警或事件中）的事件，这条条件自己开的不算；读不到进行中的事件时一律没有（各开各的）
func (h openHosts) lookup(clusterID, conditionID string) hostLookup {
	return func(subject string) string {
		if inc := h[hostKey(clusterID, subject)]; inc != nil && inc.ConditionID != conditionID {
			return inc.ID
		}
		return ""
	}
}

// openIncidentsBySubject 进行中的事件（预警或事件中；恢复观察中的不算，条件此时满足应当另开）
func (s *Service) openIncidentsBySubject(ctx context.Context) openHosts {
	list, _, err := s.sink.GetIncidents(ctx, aiops.IncidentQueryOpts{Phase: aiops.PhaseActive, Limit: maxOpenIncidents})
	if err != nil {
		log.Warn("读进行中的事件失败，这一轮条件各开各的事件", "err", err)
		return nil
	}
	out := openHosts{}
	for _, inc := range list {
		if inc.ResolvedAt != nil || (inc.State != aiops.StateWarning && inc.State != aiops.StateIncident) {
			continue
		}
		key := hostKey(inc.ClusterID, inc.Subject)
		if prev := out[key]; prev == nil || inc.StartedAt.Before(prev.StartedAt) {
			out[key] = inc // 同一对象有几起时并进最早的那起
		}
	}
	return out
}

// maxOpenIncidents 一轮最多看多少起进行中的事件（远多于正常情况）
const maxOpenIncidents = 1000

// remember 记下这条条件最近一次的样子（删掉之后恢复与关闭的通知仍能写出是哪条条件）
func (st *condState) remember(id string, c *model.AlertCondition, v verdict) {
	if c == nil {
		if st.trigger == nil {
			st.trigger = &aiops.ConditionTrigger{ID: id}
		}
		return
	}
	t := &aiops.ConditionTrigger{ID: id, Name: c.Name, Metric: c.Metric, Op: c.Op, Threshold: c.Threshold.Value,
		Unit: c.Threshold.Unit, ForSeconds: c.ForSeconds}
	if st.trigger != nil {
		t.Value = st.trigger.Value
	}
	if v.has {
		t.Value = v.worst.value
	}
	st.trigger = t
	st.severity = c.Severity
}
