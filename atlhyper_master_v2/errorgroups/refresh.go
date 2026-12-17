package errorgroups

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/subject"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

const (
	refreshEvery = time.Minute
	// refreshLag 只刷新到这么久以前：链路从应用到 ClickHouse 有批量写入的延迟，太新的一段还不全
	refreshLag = 2 * time.Minute
	// refreshMaxSpan 一次查询最多查多长（停机或 Agent 离线一阵后回来，不一次扫很长的一段，分段补）
	refreshMaxSpan = 10 * time.Minute
	// refreshMaxSegments 一轮最多补几段：停得久时分几轮补完，每轮最多补 refreshMaxSpan × 这么多
	refreshMaxSegments = 6
	refreshTimeout     = 45 * time.Second
	refreshMaxKinds    = 500
	cleanupEvery       = time.Hour
)

// Start 每分钟刷新一次在线集群；每小时清一次过了保留期的种类与回合
func (s *Service) Start() {
	log.Info("错误合并已启动", "every", refreshEvery.String(), "lag", refreshLag.String(), "retentionDays", model.ErrorRetentionDays)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		tick := time.NewTicker(refreshEvery)
		defer tick.Stop()
		cleanup := time.NewTicker(cleanupEvery)
		defer cleanup.Stop()
		s.cleanup()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-tick.C:
				s.refreshAll()
			case <-cleanup.C:
				s.cleanup()
			}
		}
	}()
}

// Stop 停止刷新，等这一轮结束
func (s *Service) Stop() {
	s.cancel()
	s.wg.Wait()
}

func (s *Service) refreshAll() {
	agents, err := s.agents.ListAgents()
	if err != nil {
		log.Warn("列 Agent 失败，本轮跳过", "err", err)
		return
	}
	for _, a := range agents {
		if a.Status != agentmodel.StatusOnline {
			continue
		}
		ctx, cancel := context.WithTimeout(s.ctx, refreshTimeout)
		if err := s.refreshCluster(ctx, a.ClusterID); err != nil {
			log.Warn("刷新错误合并失败", "cluster", a.ClusterID, "err", err)
		}
		cancel()
	}
}

// refreshWindow 下一段要查的 [start, end)；已经刷新到最新时返回 ok = false。
// 内存里没有时取库里记的（重启后接着刷，停机期间的错误不漏）；库里也没有（第一次）时只查最近一分钟。
// 落后很多时从已刷新到的时刻起取一段不超过 refreshMaxSpan 的（分段补，不跳过）；早于保留期的部分不补（补了也会被清掉）
func (s *Service) refreshWindow(ctx context.Context, clusterID string) (start, end time.Time, ok bool) {
	end = s.now().UTC().Add(-refreshLag).Truncate(time.Minute)
	s.mu.Lock()
	start = s.watermark[clusterID]
	s.mu.Unlock()
	if start.IsZero() {
		if at, found, err := s.repo.RefreshedUntil(ctx, clusterID); err != nil {
			log.Warn("读错误合并的刷新进度失败，从最近一分钟起", "cluster", clusterID, "err", err)
		} else if found {
			start = at.UTC()
		}
	}
	oldest := end.Add(-model.ErrorRetentionDays * 24 * time.Hour)
	switch {
	case start.IsZero():
		start = end.Add(-refreshEvery)
	case start.Before(oldest):
		log.Warn("错误合并落后超过保留期，更早的一段不补", "cluster", clusterID, "from", start, "to", oldest)
		start = oldest
	}
	if end.Sub(start) > refreshMaxSpan {
		end = start.Add(refreshMaxSpan)
	}
	return start, end, start.Before(end)
}

// refreshCluster 从已刷新到的时刻起一段段往后刷，直到最新或这一轮的段数用完（剩下的下一轮接着补）
func (s *Service) refreshCluster(ctx context.Context, clusterID string) error {
	for range refreshMaxSegments {
		more, err := s.refreshSegment(ctx, clusterID)
		if err != nil || !more {
			return err
		}
	}
	return nil
}

// refreshSegment 查一段的分组计数，合入库里；成功后才推进「已刷新到」。more = 刷了一段（后面可能还有）
func (s *Service) refreshSegment(ctx context.Context, clusterID string) (more bool, err error) {
	start, end, ok := s.refreshWindow(ctx, clusterID)
	if !ok {
		return false, nil
	}
	res, err := s.query.errorGroups(ctx, clusterID, command.QueryTracesParams{
		TimeWindow: windowParams(start, end), Samples: 1, Limit: refreshMaxKinds,
	}, 0)
	if err != nil {
		return false, err
	}
	if err := s.merge(ctx, clusterID, end, res.Scheme, res.Groups); err != nil {
		return false, err
	}
	// 合入成功后立刻记进度：两步之间进程退出时这一段会被重算一次（窗口只有这一步）
	if err := s.repo.SetRefreshedUntil(ctx, clusterID, end); err != nil {
		log.Warn("记错误合并的刷新进度失败（重启后会从更早处重刷）", "cluster", clusterID, "err", err)
	}
	s.mu.Lock()
	s.watermark[clusterID] = end
	s.mu.Unlock()
	s.recordRecent(clusterID, start, end, res.Groups)
	return true, nil
}

// merge 先结束安静够久的回合，再合入这一段的每一种：种类的第一次 / 最近一次、按哪一版分法记的；有没结束的一回就加次数
// （那一回的事件号还空着、这时对上了进行中的事件就补上一次），没有就开新的一回
func (s *Service) merge(ctx context.Context, clusterID string, end time.Time, scheme int, groups []apm.ErrorGroupStat) error {
	if _, err := s.repo.CloseQuietEpisodes(ctx, clusterID, end.Add(-model.ErrorQuietHours*time.Hour)); err != nil {
		return fmt.Errorf("结束安静的回合: %w", err)
	}
	var m incidentMatcher
	if len(groups) > 0 {
		m = s.matcher(ctx, clusterID)
	}
	for i := range groups {
		g := &groups[i]
		fp := Fingerprint(g.ErrorGroupKey)
		if err := s.repo.UpsertGroup(ctx, &database.ErrorGroup{
			ClusterID: clusterID, Fingerprint: fp, Service: g.Service, Namespace: g.Namespace,
			ErrorType: g.ErrorType, Operation: g.Operation, Peer: g.Peer, Class: g.Class, FirstSeen: g.FirstAt, LastSeen: g.LastAt, Scheme: scheme,
			StatusCode: g.StatusCode, Method: g.Method, Environment: g.Environment, LegacyFingerprint: LegacyFingerprint(g.ErrorGroupKey),
		}); err != nil {
			return fmt.Errorf("合入错误种类: %w", err)
		}
		open, found, err := s.repo.OpenEpisode(ctx, clusterID, fp)
		if err != nil {
			return fmt.Errorf("读没结束的一回: %w", err)
		}
		if found {
			if err := s.repo.AddToEpisode(ctx, clusterID, fp, open.StartedAt, g.Count); err != nil {
				return fmt.Errorf("回合加次数: %w", err)
			}
			if open.IncidentID == "" {
				if id := m.incidentOf(g); id != "" {
					if _, err := s.repo.FillEpisodeIncident(ctx, clusterID, fp, open.StartedAt, id); err != nil {
						return fmt.Errorf("回合补上事件: %w", err)
					}
				}
			}
			continue
		}
		if err := s.repo.InsertEpisode(ctx, &database.ErrorGroupEpisode{
			ClusterID: clusterID, Fingerprint: fp, StartedAt: g.FirstAt, Count: g.Count,
			IncidentID: m.incidentOf(g),
		}); err != nil {
			return fmt.Errorf("开新的一回: %w", err)
		}
	}
	return nil
}

// activeIncidents 这个集群进行中的事件；读不到时一回照样开，只是不记事件
func (s *Service) activeIncidents(ctx context.Context, clusterID string) []*aiops.Incident {
	if s.incidents == nil {
		return nil
	}
	list, _, err := s.incidents.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Phase: aiops.PhaseActive, Limit: 200})
	if err != nil {
		log.Warn("读进行中的事件失败", "cluster", clusterID, "err", err)
		return nil
	}
	return list
}

// snapshot 集群的最新快照；没有或读不到时为 nil（挂事件只按同名）
func (s *Service) snapshot(clusterID string) *cluster.ClusterSnapshot {
	if s.snaps == nil {
		return nil
	}
	snap, err := s.snaps.GetSnapshot(clusterID)
	if err != nil {
		return nil
	}
	return snap
}

// incidentMatcher 一段里认错误属于哪起进行中的事件要用的：进行中的事件、最新快照、进行中事件的被连带对象
type incidentMatcher struct {
	snap   *cluster.ClusterSnapshot
	active []*aiops.Incident
	owners map[string]string
}

// matcher 这个集群此刻的；读不到的那一项为空（只按剩下的认）
func (s *Service) matcher(ctx context.Context, clusterID string) incidentMatcher {
	m := incidentMatcher{active: s.activeIncidents(ctx, clusterID), snap: s.snapshot(clusterID)}
	if s.incidents != nil {
		m.owners = s.incidents.ActiveImpactOwners(ctx, clusterID)
	}
	return m
}

// incidentOf 一种错误属于哪起进行中的事件：先认出错的服务自己；再认对端（调用别人那一段出错、不是调用方的问题时，
// 对端按调用边同一个函数 ClusterSnapshot.ResolvePeer 解析成服务）；再认「这个服务是某起事件的被连带对象」。都没有为空串
func (m incidentMatcher) incidentOf(g *apm.ErrorGroupStat) string {
	if id := incidentFor(m.snap, m.active, g.Namespace, g.Service, g.Environment); id != "" {
		return id
	}
	if g.Peer != "" && g.Class != apm.ErrorClassClient && m.snap != nil {
		// 错误分组还不带调用方的 K8s 命名空间：短主机名按服务命名空间认（与以前一样）
		if peer, ok := m.snap.ResolvePeer(cluster.PeerCaller{Namespace: g.Namespace, K8sNamespace: g.Namespace}, g.Peer, g.Peer); ok {
			if id := incidentFor(m.snap, m.active, peer.Namespace, peer.Name, peer.Env); id != "" {
				return id
			}
		}
	}
	if g.Namespace != "" {
		return ownerOfService(m.owners, g.Namespace, g.Service, g.Environment)
	}
	return ""
}

// ownerOfService 被连带对象表里这个服务的事件：先按带环境的键（错误分组带环境）；再按不带环境的键；
// 环境为空（旧版 Agent）时按命名空间与服务名认带环境的键，几个环境各有一起时取键最小的那个（结果稳定）
func ownerOfService(owners map[string]string, namespace, service, env string) string {
	if env != "" {
		if id, ok := owners[aiops.ServiceKey(namespace, service, env)]; ok {
			return id
		}
	}
	if id, ok := owners[aiops.EntityKey(namespace, "service", service)]; ok {
		return id
	}
	if env != "" {
		return ""
	}
	best, bestKey := "", ""
	for key, id := range owners {
		if sid, ok := aiops.ParseServiceKey(key); ok && sid.Namespace == namespace && sid.Name == service && (bestKey == "" || key < bestKey) {
			best, bestKey = id, key
		}
	}
	return best
}

// incidentFor 主体就是这个服务的进行中事件：同一个命名空间、同名，或按服务名对应规则（ClusterSnapshot.ResolveService）
// 认到同一个工作负载（主体是它的工作负载，或是名字不同的 K8s Service）；没有快照时只按同名；没有为空串。
// 主体是带环境的服务实体、而这一种错误的环境不同时不算（同名服务的另一个环境）
func incidentFor(snap *cluster.ClusterSnapshot, active []*aiops.Incident, namespace, service, env string) string {
	key := ""
	if snap != nil && namespace != "" {
		key = snap.ResolveService(namespace, service).WorkloadKey()
	}
	for _, inc := range active {
		if namespace != "" && inc.SubjectNamespace != namespace {
			continue
		}
		if id, ok := aiops.ParseServiceKey(inc.Subject); ok && id.Env != "" && env != "" && id.Env != env {
			continue
		}
		if inc.SubjectName == service {
			return inc.ID
		}
		if key == "" {
			continue
		}
		subjectKey := subject.WorkloadKey(inc.Subject)
		if _, kind, name := aiops.SplitEntityKey(inc.Subject); subjectKey == "" && kind == "service" {
			subjectKey = snap.ResolveService(namespace, name).WorkloadKey()
		}
		if subjectKey == key {
			return inc.ID
		}
	}
	return ""
}

// cleanup 删掉过了保留期的；有调用方（Start）、有启动日志、有测试（G7）
func (s *Service) cleanup() {
	ctx, cancel := context.WithTimeout(s.ctx, refreshTimeout)
	defer cancel()
	n, err := s.repo.DeleteBefore(ctx, s.now().Add(-model.ErrorRetentionDays*24*time.Hour))
	if err != nil {
		log.Warn("清理过期的错误种类失败", "err", err)
		return
	}
	if n > 0 {
		log.Info("清理过期的错误种类与回合", "rows", n)
	}
}
