package resources

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"AtlHyper/atlhyper_master/api/convert"
	servicesquery "AtlHyper/atlhyper_master/api/query/services"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/common/logger"
	"AtlHyper/model/cluster"
)

// 事件只在最近这么多起里找
var searchLog = logger.Module("Search")

const searchIncidentWindow = 300

// SearchQuery ⌘K 搜索（满足 service.QuerySearch）
type SearchQuery struct {
	store       datahub.Store
	aiopsEngine aiops.Engine      // 可为 nil：不搜事件
	errors      ErrorSearchSource // 可为 nil：不搜错误
}

// ErrorSearchSource 库里记着的错误种类（errorgroups.Service 满足）
type ErrorSearchSource interface {
	SearchCandidates(ctx context.Context, clusterID string) ([]model.ErrorGroupBrief, error)
}

// SetErrorSource 接上错误种类：⌘K 也搜错误
func (q *SearchQuery) SetErrorSource(src ErrorSearchSource) { q.errors = src }

// NewSearchQuery 创建 SearchQuery
func NewSearchQuery(store datahub.Store, engine aiops.Engine) *SearchQuery {
	return &SearchQuery{store: store, aiopsEngine: engine}
}

type scoredHit struct {
	hit   model.SearchHit
	score int // 3 完全相同 / 2 前缀 / 1 包含
}

// Search 见 service.QuerySearch：完全相同 > 前缀 > 包含；同分时出问题的在前，再按种类与名字
func (q *SearchQuery) Search(ctx context.Context, clusterID, text string, limit int, canReadContent bool) (*model.SearchResult, error) {
	needle := strings.ToLower(strings.TrimSpace(text))
	if n := utf8.RuneCountInString(needle); n == 0 || n > model.MaxSearchQuery {
		return nil, model.ErrSearchQuery
	}
	if limit <= 0 || limit > model.MaxSearchLimit {
		limit = model.DefaultSearchMax
	}
	var hits []scoredHit
	add := func(name string, h model.SearchHit) {
		if s := matchScore(strings.ToLower(name), needle); s > 0 {
			hits = append(hits, scoredHit{hit: h, score: s})
		}
	}
	// 一类读失败只少那一类（记日志、在结果里标出来），其余照常搜
	unavailable := []string{}
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		searchLog.Warn("搜索读快照失败，集群资源这一类没搜", "cluster", clusterID, "err", err)
		unavailable = append(unavailable, model.SearchSourceResources)
	} else if snap != nil {
		searchSnapshot(snap, add)
	}
	if q.aiopsEngine != nil {
		incidents, _, err := q.aiopsEngine.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Limit: searchIncidentWindow})
		if err != nil {
			searchLog.Warn("搜索读事件失败，事件这一类没搜", "cluster", clusterID, "err", err)
			unavailable = append(unavailable, model.SearchSourceIncidents)
			incidents = nil
		}
		seenSubject := map[string]bool{}
		for _, inc := range incidents { // 按开始时间倒序：同一主体只留最近的那起
			if seenSubject[inc.Subject] {
				continue
			}
			seenSubject[inc.Subject] = true
			h := incidentHit(inc)
			add(inc.ID, h)
			add(inc.SubjectName, h)
		}
	}
	if q.errors != nil {
		groups, err := q.errors.SearchCandidates(ctx, clusterID)
		if err != nil {
			searchLog.Warn("搜索读错误种类失败，错误这一类没搜", "cluster", clusterID, "err", err)
			unavailable = append(unavailable, model.SearchSourceErrors)
		}
		for _, g := range groups {
			// 调用别人出的错，被调的路径对没有 traces.read 的人既不显示、也不参与匹配（model.ErrorCallView）
			op, _, opHidden, _ := model.ErrorCallView(g.Call, canReadContent, g.Operation, "")
			label := g.Type
			if label == "" {
				label = op
			}
			sub := subtitle("error", "service", g.Service, "operation", op)
			if opHidden {
				sub = subtitle(model.SearchSubtitleErrorCall, "service", g.Service)
				if label == "" {
					label = g.Service
				}
			}
			h := model.SearchHit{Kind: model.SearchError, Entity: model.SearchEntity{ID: g.Fingerprint, Namespace: g.Namespace, Name: g.Service},
				Label: label, Subtitle: sub}
			add(g.Type, h)
			add(op, h)
			add(g.Service, h)
		}
	}
	out := rankHits(hits, limit)
	out.Unavailable = unavailable
	return out, nil
}

func searchSnapshot(snap *cluster.ClusterSnapshot, add func(string, model.SearchHit)) {
	service := func(ns, name string) {
		add(name, model.SearchHit{Kind: model.SearchService, Entity: model.SearchEntity{Namespace: ns, Name: name}, Label: name,
			Subtitle: subtitle("service", "namespace", ns)})
	}
	if snap.OTel != nil {
		for _, s := range snap.OTel.APMServices {
			service(s.Namespace, s.Name)
		}
	}
	for _, s := range servicesquery.UntracedServices(snap) {
		service(s.Summary.Namespace, s.Summary.Name)
	}
	replaced := cluster.FindReplacedPods(snap)
	for i := range snap.Pods {
		p := &snap.Pods[i]
		// 状态与颜色与 Pod 清单同一条规则：给原因代码与阶段，页面用同一张文案表翻译（不给 K8s 原文）
		tone := ""
		switch convert.PodShownLevel(p, replaced) {
		case model.StatusError:
			tone = "crit"
		case model.StatusWarning:
			tone = "warn"
		}
		add(p.GetName(), model.SearchHit{Kind: model.SearchPod, Entity: model.SearchEntity{ResourceKind: "pod", Namespace: p.GetNamespace(), Name: p.GetName()},
			Label: p.GetName(), Subtitle: subtitle("pod", "namespace", p.GetNamespace(), "phase", p.Status.Phase, "reason", convert.PodStatusReason(p)), Tone: tone})
	}
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		tone := ""
		if !n.IsReady() {
			tone = "crit"
		}
		add(n.GetName(), model.SearchHit{Kind: model.SearchNode, Entity: model.SearchEntity{Name: n.GetName()}, Label: n.GetName(),
			Subtitle: subtitle("node", "ready", fmt.Sprint(n.IsReady())), Tone: tone})
	}
	workload := func(kind, ns, name string, healthy bool) {
		tone := ""
		if !healthy {
			tone = "warn"
		}
		add(name, model.SearchHit{Kind: model.SearchWorkload, Entity: model.SearchEntity{ResourceKind: kind, Namespace: ns, Name: name}, Label: name,
			Subtitle: subtitle("workload", "kind", kind, "namespace", ns), Tone: tone})
	}
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		workload("deployment", d.GetNamespace(), d.GetName(), d.IsHealthy())
	}
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i]
		workload("statefulset", s.Summary.Namespace, s.Summary.Name, s.IsHealthy())
	}
	for i := range snap.DaemonSets {
		d := &snap.DaemonSets[i]
		workload("daemonset", d.Summary.Namespace, d.Summary.Name, d.IsHealthy())
	}
	for i := range snap.CronJobs {
		c := &snap.CronJobs[i]
		workload("cronjob", c.Namespace, c.Name, true)
	}
	// 对外域名：HTTPRoute 与 Ingress 合并后的那份（每个域名一条）
	for _, route := range snap.EntryRoutes() {
		add(route.Host, model.SearchHit{Kind: model.SearchIngress, Entity: model.SearchEntity{Name: route.Host}, Label: route.Host, Subtitle: subtitle("ingress")})
	}
	searchMiddleware(snap, add)
}

// matchScore 3 完全相同 / 2 前缀 / 1 包含 / 0 不匹配
func matchScore(name, needle string) int {
	switch {
	case name == needle:
		return 3
	case strings.HasPrefix(name, needle):
		return 2
	case strings.Contains(name, needle):
		return 1
	}
	return 0
}

var toneRank = map[string]int{"crit": 0, "warn": 1, "": 2}

// kindRank 同分同状态时的种类顺序：活着的对象在前，事件在后（进行中的事件有 tone，已经靠状态排到前面）
var kindRank = map[string]int{model.SearchService: 0, model.SearchWorkload: 1, model.SearchPod: 2, model.SearchNode: 3, model.SearchIngress: 4, model.SearchMiddleware: 5, model.SearchIncident: 6, model.SearchError: 7}

// rankHits 同一对象匹配多次（事件按编号和名字）只留分高的；排序后截到 limit
func rankHits(hits []scoredHit, limit int) *model.SearchResult {
	best := map[string]scoredHit{}
	key := func(h model.SearchHit) string {
		return h.Kind + "|" + h.Entity.ResourceKind + "|" + h.Entity.Namespace + "|" + h.Entity.Name + "|" + h.Entity.ID
	}
	for _, h := range hits {
		k := key(h.hit)
		if old, ok := best[k]; !ok || h.score > old.score {
			best[k] = h
		}
	}
	list := make([]scoredHit, 0, len(best))
	for _, h := range best {
		list = append(list, h)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if toneRank[a.hit.Tone] != toneRank[b.hit.Tone] {
			return toneRank[a.hit.Tone] < toneRank[b.hit.Tone]
		}
		if kindRank[a.hit.Kind] != kindRank[b.hit.Kind] {
			return kindRank[a.hit.Kind] < kindRank[b.hit.Kind]
		}
		return key(a.hit) < key(b.hit)
	})
	out := &model.SearchResult{Hits: []model.SearchHit{}, Unavailable: []string{}}
	for i, h := range list {
		if i == limit {
			out.Truncated = true
			break
		}
		out.Hits = append(out.Hits, h.hit)
	}
	return out
}

func subtitle(code string, kv ...string) model.SearchSubtitle {
	p := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		p[kv[i]] = kv[i+1]
	}
	return model.SearchSubtitle{Code: code, Params: p}
}

// incidentHit 一起事件的搜索结果；expected = 现在按计划内的中断算
func incidentHit(inc *aiops.Incident) model.SearchHit {
	return model.SearchHit{Kind: model.SearchIncident, Entity: model.SearchEntity{ID: inc.ID, Namespace: inc.SubjectNamespace, Name: inc.SubjectName},
		Label: inc.SubjectName, Tone: incidentTone(inc),
		Subtitle: subtitle("incident", "id", inc.ID, "state", string(inc.State), "severity", inc.Severity, "expected", strconv.FormatBool(inc.IsExpected()), "subjectType", inc.SubjectType)}
}

// incidentTone 进行中的事件按严重度：严重、高为 crit，其余 warn；已恢复的、计划内的中断不标
func incidentTone(inc *aiops.Incident) string {
	if inc.IsExpected() {
		return ""
	}
	if inc.State != aiops.StateWarning && inc.State != aiops.StateIncident {
		return ""
	}
	if inc.Severity == severity.Critical || inc.Severity == severity.High {
		return "crit"
	}
	return "warn"
}
