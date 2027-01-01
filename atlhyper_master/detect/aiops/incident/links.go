// atlhyper_master_v2/aiops/incident/links.go
// 拓扑归并的关联：落库、恢复、详情与列表里的关联信息
package incident

import (
	"context"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// ApplyLinks 把关联变化落库（经写入队列，失败会重试）：RootIncidentID 为空 = 解除
func (s *Store) ApplyLinks(ctx context.Context, changes []aiops.IncidentLink) {
	writes := make([]pendingWrite, 0, len(changes))
	for _, change := range changes {
		change := change
		if change.RootIncidentID == "" {
			writes = append(writes, pendingWrite{"解除事件关联 " + change.IncidentID, func(ctx context.Context) error {
				return s.repo.UnlinkIncident(ctx, change.IncidentID, change.At)
			}})
			continue
		}
		path, _ := json.Marshal(change.Path)
		record := &database.AIOpsIncidentLink{
			IncidentID: change.IncidentID, ClusterID: change.ClusterID, RootIncidentID: change.RootIncidentID,
			Path: string(path), LinkedAt: change.At,
		}
		writes = append(writes, pendingWrite{"写入事件关联 " + change.IncidentID, func(ctx context.Context) error {
			return s.repo.SaveLink(ctx, record)
		}})
	}
	if len(writes) > 0 {
		s.submit(ctx, writes...)
	}
}

// activeLinks 当前有效的关联（clusterID 为空 = 全部集群）；读不到时为空
func (s *Store) activeLinks(ctx context.Context, clusterID string) []aiops.IncidentLink {
	rows, err := s.repo.ListActiveLinks(ctx, clusterID)
	if err != nil {
		log.Warn("读取事件关联失败", "cluster", clusterID, "err", err)
		return nil
	}
	links := make([]aiops.IncidentLink, 0, len(rows))
	for _, row := range rows {
		links = append(links, toAIOpsLink(row))
	}
	return links
}

// everLinks 曾经有过的关联（含已解除的）；读不到时为空
func (s *Store) everLinks(ctx context.Context, clusterID string) []aiops.IncidentLink {
	rows, err := s.repo.ListEverLinks(ctx, clusterID)
	if err != nil {
		log.Warn("读取事件关联失败", "cluster", clusterID, "err", err)
		return nil
	}
	links := make([]aiops.IncidentLink, 0, len(rows))
	for _, row := range rows {
		links = append(links, toAIOpsLink(row))
	}
	return links
}

// ActiveLinksWithSubjects 全部集群当前有效的关联，补上受影响事件的主体（启动时发给订阅者：通知里列影响范围要用）
func (s *Store) ActiveLinksWithSubjects(ctx context.Context) []aiops.IncidentLink {
	links := s.activeLinks(ctx, "")
	for i := range links {
		if inc, err := s.repo.GetByID(ctx, links[i].IncidentID); err == nil && inc != nil {
			links[i].Subject = inc.Subject
		}
	}
	return links
}

func toAIOpsLink(row *database.AIOpsIncidentLink) aiops.IncidentLink {
	var path []aiops.LinkPathStep
	if err := json.Unmarshal([]byte(row.Path), &path); err != nil || path == nil {
		path = []aiops.LinkPathStep{}
	}
	aiops.LabelPath(path)
	return aiops.IncidentLink{
		ClusterID: row.ClusterID, IncidentID: row.IncidentID, RootIncidentID: row.RootIncidentID, Path: path, At: row.LinkedAt,
	}
}

// annotateLinks 列表里的每条事件带上关联：受影响的写源头、源头写受影响数；grouped 时源头再带上受影响事件的摘要
func (s *Store) annotateLinks(ctx context.Context, clusterID string, incidents []*aiops.Incident, grouped bool) {
	links := s.everLinks(ctx, clusterID) // 归并过的一直算在源头下（解除了也算）
	if len(links) == 0 {
		return
	}
	rootOf := make(map[string]string, len(links))
	children := map[string][]aiops.IncidentLink{}
	for _, link := range links {
		rootOf[link.IncidentID] = link.RootIncidentID
		children[link.RootIncidentID] = append(children[link.RootIncidentID], link)
	}
	rootRefs := map[string]*aiops.IncidentLinkRef{} // 同一页里多个受影响事件常指向同一个源头：只读一次
	for _, inc := range incidents {
		inc.RootIncidentID = rootOf[inc.ID]
		inc.LinkedCount = len(children[inc.ID])
		if inc.RootIncidentID != "" {
			ref, cached := rootRefs[inc.RootIncidentID]
			if !cached {
				if refs := s.linkRefs(ctx, []aiops.IncidentLink{{IncidentID: inc.RootIncidentID}}, false); len(refs) == 1 {
					ref = &refs[0]
				}
				rootRefs[inc.RootIncidentID] = ref
			}
			inc.Root = ref
		}
		if grouped && inc.LinkedCount > 0 {
			inc.Impacted = s.linkRefs(ctx, children[inc.ID], false)
		}
	}
}

// annotateDetailLinks 详情：归到的源头（带路径），以及归到它下面的受影响事件（带路径）
func (s *Store) annotateDetailLinks(ctx context.Context, detail *aiops.IncidentDetail) {
	root, children, impacted := s.linksOf(ctx, detail.ClusterID, detail.ID)
	if root != nil {
		detail.Root = root
		detail.RootIncidentID = root.IncidentID
	}
	detail.LinkedCount = children
	detail.Impacted = impacted
}

// IncidentLinks 一起事件的归并关系：归到的源头与归到它下面的受影响事件（都带路径与关联时刻），与详情的 root / impacted 同一份
// （曾经有过的关联，解除了也算）。调查与复盘的上下文、AI 工具都读它
func (s *Store) IncidentLinks(ctx context.Context, clusterID, incidentID string) (root *aiops.IncidentLinkRef, impacted []aiops.IncidentLinkRef) {
	root, _, impacted = s.linksOf(ctx, clusterID, incidentID)
	return root, impacted
}

// linksOf 见 IncidentLinks；children 是归到它下面的关联条数（含事件已读不到的）
func (s *Store) linksOf(ctx context.Context, clusterID, incidentID string) (root *aiops.IncidentLinkRef, children int, impacted []aiops.IncidentLinkRef) {
	var below []aiops.IncidentLink
	for _, link := range s.everLinks(ctx, clusterID) {
		switch {
		case link.IncidentID == incidentID:
			if refs := s.linkRefs(ctx, []aiops.IncidentLink{{IncidentID: link.RootIncidentID, Path: link.Path, At: link.At}}, true); len(refs) == 1 {
				root = &refs[0]
			}
		case link.RootIncidentID == incidentID:
			below = append(below, link)
		}
	}
	return root, len(below), s.linkRefs(ctx, below, true)
}

// linkRefs 关联另一端事件的摘要（按 IncidentID 取事件）；withPath 时带上路径与关联时刻。事件读不到的跳过
func (s *Store) linkRefs(ctx context.Context, links []aiops.IncidentLink, withPath bool) []aiops.IncidentLinkRef {
	refs := make([]aiops.IncidentLinkRef, 0, len(links))
	for _, link := range links {
		inc, err := s.repo.GetByID(ctx, link.IncidentID)
		if err != nil || inc == nil {
			continue
		}
		ref := refOf(toAIOpsIncident(inc))
		if withPath {
			at := link.At
			ref.Path, ref.LinkedAt = link.Path, &at
		}
		refs = append(refs, ref)
	}
	return refs
}

// ApplyCoGroup 把几起事件记进同一组（同一时刻一起出问题的；经写入队列，排在建事件那一行之后）
func (s *Store) ApplyCoGroup(ctx context.Context, groupID string, incidentIDs []string) {
	ids := append([]string(nil), incidentIDs...)
	s.submit(ctx, pendingWrite{"记下同时发生的一组 " + groupID, func(ctx context.Context) error {
		return s.repo.SetCoGroup(ctx, groupID, ids)
	}})
}

// ApplyBlamed 记下一起事件多出来的时间或失败花在哪一处（经写入队列）
func (s *Store) ApplyBlamed(ctx context.Context, incidentID, blamed string) {
	s.submit(ctx, pendingWrite{"记下事件 " + incidentID + " 是哪一处带的", func(ctx context.Context) error {
		return s.repo.SetBlamed(ctx, incidentID, blamed)
	}})
}

// ApplyCoGroupRule 记下一起事件按副本归组的规则（排进同一个写入队列，在记组之前）
func (s *Store) ApplyCoGroupRule(ctx context.Context, incidentID, rule string) {
	s.submit(ctx, pendingWrite{"记下事件 " + incidentID + " 的归组规则", func(ctx context.Context) error {
		return s.repo.SetCoGroupRule(ctx, incidentID, rule)
	}})
}

// TroubledTimes 这个对象 since 以来自己坏过几次、其中 lately 以来几次：各起事件与它们的复发。
// 和别处一起坏过、合成一件的不算：那几次不是它自己的毛病
func (s *Store) TroubledTimes(ctx context.Context, clusterID, subjectKey string, since, lately time.Time) (times, recent int, err error) {
	rows, err := s.repo.ListByEntity(ctx, clusterID, []string{subjectKey}, since)
	if err != nil {
		return 0, 0, err
	}
	for _, row := range rows {
		if row.Subject != subjectKey || cogroup.IsOneCauseRule(row.CoGroupRule) {
			continue
		}
		times += 1 + row.Recurrence
		if !row.StartedAt.Before(lately) {
			recent += 1 + row.Recurrence
		}
	}
	return times, recent, nil
}

// CoGroupRows 启动时放回归组判断要的事件（since 之后开立的、没关闭的组员）；读不到时为空（只留日志）
func (s *Store) CoGroupRows(ctx context.Context, since time.Time) []*database.AIOpsIncident {
	rows, err := s.repo.ListForCoGroups(ctx, since)
	if err != nil {
		log.Warn("读同时发生的组失败，之后开立的事件照常归组，已有的组员通知不合并", "err", err)
		return nil
	}
	return rows
}
