package alertcond

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

const (
	tickEvery   = 30 * time.Second
	tickTimeout = 20 * time.Second
)

// restoreRetryWaits 启动时读没关闭的事件失败后，隔多久再读（逐次加长）；全部用完仍失败则启动失败
var restoreRetryWaits = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}

// Start 从没关闭的条件事件恢复进度，然后每 30 秒判一次。
// 没关闭的事件读不出来时重试，仍读不出来返回 error、不开始判断：带着空的进度判，同一个持续过线的条件会另开一起
func (s *Service) Start() error {
	if err := s.restoreWithRetry(); err != nil {
		return fmt.Errorf("恢复告警条件的进度失败: %w", err)
	}
	if s.gate != nil && s.agents != nil {
		log.Info("自带检测接到告警条件：从外面打不开、证书快到期按在线集群路由里的域名各判一条，过线开事件",
			string(model.DetectorProbeUnreachable), s.gate.Enabled(model.DetectorProbeUnreachable),
			string(model.DetectorCertExpiring), s.gate.Enabled(model.DetectorCertExpiring))
	}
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
	return nil
}

// restoreWithRetry 按 restoreRetryWaits 重试 restore；读失败之前不改进度，重试是安全的
func (s *Service) restoreWithRetry() error {
	err := s.restore()
	for _, wait := range restoreRetryWaits {
		if err == nil {
			return nil
		}
		log.Warn("读没关闭的事件失败，稍后重试", "after", wait, "err", err)
		if s.waitRetry(wait) != nil {
			return err
		}
		err = s.restore()
	}
	return err
}

// waitRetry 等 d 再重试；停止时提前返回
func (s *Service) waitRetry(d time.Duration) error {
	if s.retrySleep != nil {
		return s.retrySleep(s.ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-s.ctx.Done():
		return s.ctx.Err()
	case <-t.C:
		return nil
	}
}

// Stop 停止判断，等这一轮结束
func (s *Service) Stop() {
	s.cancel()
	s.wg.Wait()
}

// restore 先接着库里存的判断进度（过线计时、开的或并进的事件、恢复观察），再与库里由条件开立、没关闭的事件对账：
// 每轮是先写事件变化、后存进度，停机落在两步之间（或存进度失败）时进度会落后于事件——
// 进度里不是这条条件自己那起没关闭的事件时，以库里的事件为准接着管，否则下一轮会再开一起、旧的没人管。
// 没存进度的条件事件（存进度之前开的）同样按事件状态接着管；恢复观察从现在起计。
// 没关闭的事件读不出来时返回 error、不动进度（与「没有没关闭的事件」区分开）；进度读不出来时只按事件接（计时从现在起）
func (s *Service) restore() error {
	ctx, cancel := context.WithTimeout(s.ctx, tickTimeout)
	defer cancel()
	progress, err := s.repo.ListProgress(ctx)
	if err != nil {
		log.Warn("读告警条件的判断进度失败，只按没关闭的事件恢复", "err", err)
	}
	incidents, err := s.sink.OpenIncidents(ctx)
	if err != nil {
		return err
	}
	open := make(map[string]*aiops.Incident, len(incidents))
	for _, inc := range incidents {
		if inc.ResolvedAt == nil && inc.State != aiops.StateStable {
			open[inc.ID] = inc
		}
	}
	// 每条条件（与每条自带条件）自己开的、没关闭的事件：全部（对账用）与最新的那起（接管用）
	ownOpen := map[string]map[string]bool{}
	latestOwn := map[string]*aiops.Incident{}
	for _, inc := range open {
		owner := ownerOf(inc)
		if (inc.Source != database.IncidentSourceCondition && inc.Source != database.IncidentSourceDetector) || owner == "" {
			continue
		}
		if ownOpen[owner] == nil {
			ownOpen[owner] = map[string]bool{}
		}
		ownOpen[owner][inc.ID] = true
		if prev := latestOwn[owner]; prev == nil || inc.StartedAt.After(prev.StartedAt) {
			latestOwn[owner] = inc
		}
	}
	recovered := loadRecoveryStarts(ctx, s.sink, open)
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	behind := 0
	for _, p := range progress {
		st, ok := stateFromProgress(p, now, open, recovered)
		if !ok {
			continue
		}
		if latestOwn[p.ConditionID] != nil && !ownOpen[p.ConditionID][st.incidentID] {
			behind++ // 进度落后于库里的条件事件：下面按事件接
			continue
		}
		if ownOpen[p.ConditionID][st.incidentID] && st.alignWithIncident(open[st.incidentID], now, recovered) {
			behind++
		}
		s.states[p.ConditionID] = st
	}
	fromProgress := len(s.states)
	for id, inc := range latestOwn {
		if _, ok := s.states[id]; ok {
			continue // 已按存的进度接上
		}
		st := &condState{clusterID: inc.ClusterID, phase: phaseFiring, incidentID: inc.ID, recurrence: inc.Recurrence,
			occurrences: []time.Time{inc.StartedAt}, subject: inc.Subject, rootCause: inc.RootCause, clearSince: now, severity: inc.Severity}
		if inc.Detector != nil {
			st.detector = &aiops.DetectorTrigger{Key: inc.Detector.Key, Target: inc.Detector.Target}
		}
		if inc.State == aiops.StateRecovery {
			st.phase, st.recovering, st.recoveredAt = phaseRecovering, now, recovered.of(inc)
		}
		s.states[id] = st
	}
	log.Info("告警条件的进度已恢复", "fromProgress", fromProgress, "fromIncidents", len(s.states)-fromProgress, "progressBehindIncident", behind)
	return nil
}

// alignWithIncident 进度里的阶段与库里自己那起事件的状态对不上（进入恢复观察或复发已写、进度没存上）：按事件的状态接着管，
// 不再发一次同样的变化。返回是否改过；恢复观察从现在起计
func (st *condState) alignWithIncident(inc *aiops.Incident, now time.Time, recovered recoveryStarts) bool {
	ongoing := inc.State == aiops.StateWarning || inc.State == aiops.StateIncident
	switch {
	case inc.State == aiops.StateRecovery && st.phase == phaseFiring:
		st.phase, st.recovering, st.recoveredAt = phaseRecovering, now, recovered.of(inc)
	case ongoing && st.phase == phaseRecovering:
		st.phase, st.recovering = phaseFiring, time.Time{}
		st.recurrence = max(st.recurrence, inc.Recurrence)
	default:
		return false
	}
	return true
}

// round 一轮里读数据、判条件共用的时限
func (s *Service) round() (context.Context, context.CancelFunc) {
	if s.newRound != nil {
		return s.newRound(s.ctx)
	}
	return context.WithTimeout(s.ctx, tickTimeout)
}

// tick 判一轮：启用的条件 + 还有进度的条件（停用、删掉的按回到线内处理），再判自带条件（见 builtin.go）
func (s *Service) tick() {
	ctx, cancel := s.round()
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
	var round []stepped
	var progress []*database.AlertConditionProgress
	s.mu.Lock()
	ids := make(map[string]bool, len(conds)+len(s.states))
	for id, c := range conds {
		if c.Enabled {
			ids[id] = true
		}
	}
	for id, st := range s.states {
		if st.detector == nil {
			ids[id] = true
		}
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
		s.refreshExpected(st)
		emits, drop := st.step(now, c, v, st.trigger, hosts.lookup(st.clusterID, id), s.planFor(ctx, st, c, now))
		out = append(out, emits...)
		if drop {
			delete(s.states, id)
			continue
		}
		if len(emits) == 0 {
			round = append(round, stepped{st: st, c: c, v: v, trigger: st.trigger})
		}
		progress = append(progress, st.toProgress(id, now))
	}
	builtin, kept, rest := s.stepBuiltins(ctx, views, hosts, s.builtinItems(views), now)
	out = append(out, builtin...)
	out = append(out, s.reviewExpected(ctx, append(round, rest...), now)...)
	for _, id := range kept {
		progress = append(progress, s.states[id].toProgress(id, now))
	}
	s.mu.Unlock()

	// 落库与通知在锁外做：订阅者可能较慢。写不用这一轮的时限，也不共用一个：读探测状态等到超时会把整轮时间用完，
	// 接着用它写就一定写不进——事件变化晚一步才进库，判断进度丢这一轮，重启后接不上
	s.writeWithin(func(ctx context.Context) {
		for _, e := range out {
			s.sink.RecordExternalTransition(ctx, e.transition, e.risk)
		}
	})
	s.writeWithin(func(ctx context.Context) { s.saveProgress(ctx, progress) })
}

// writeTimeout 一轮判完之后写库的时限：事件变化、判断进度各有各的
const writeTimeout = 10 * time.Second

// writeWithin 用单独的时限写库；停止时也写完这一次（Stop 等这一轮结束）
func (s *Service) writeWithin(write func(ctx context.Context)) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), writeTimeout)
	defer cancel()
	write(ctx)
}

// openHosts 进行中的事件按（集群, 对象）
type openHosts map[string]*aiops.Incident

func hostKey(clusterID, subject string) string { return clusterID + "\x00" + subject }

// lookup 给一条条件用的查找：同一对象正在进行（预警或事件中）的事件，这条条件（或自带条件）自己开的不算；读不到进行中的事件时一律没有（各开各的）
func (h openHosts) lookup(clusterID, conditionID string) hostLookup {
	return func(subject string) string {
		if inc := h[hostKey(clusterID, subject)]; inc != nil && ownerOf(inc) != conditionID {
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
