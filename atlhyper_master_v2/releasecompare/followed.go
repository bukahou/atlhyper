package releasecompare

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// statsStaleAfter 快照里的服务统计旧过这么久就不拿来看好了没有
const statsStaleAfter = 5 * time.Minute

// followedRelease 跟着看的一次发布（一分钟内的几条合成一次）
type followedRelease struct {
	ids      []string // 合成这一次的各条
	workload string
	detail   json.RawMessage
	at       time.Time // 从这一分钟起算发布后：同一分钟里发的几个合用同一组查询
	prev     time.Time // 同一个对象前一版的那一分钟；没有为零值
	nextAt   string    // 后一版的时刻
	next     *followedRelease
	check    model.ReleaseCheck
}

// followed 变更记录（新的在前）→ 要跟的发布，新的在前；没有记下「等着算」的（以前的发布）不跟，但仍算前后一版
func followed(rows []database.ChangeEvent) []*followedRelease {
	items := make([]model.ChangeItem, len(rows))
	for i, e := range rows {
		items[i] = model.ChangeItem{ID: e.ID, At: database.Stamp(e.At), Kind: e.Kind, Entity: model.ChangeEntity{Key: e.EntityKey}, Detail: json.RawMessage(e.Detail)}
	}
	stored := map[string]string{}
	for _, e := range rows {
		stored[e.ID] = e.ReleaseCheck
	}
	var out []*followedRelease
	last := map[string]*followedRelease{} // 对象 → 它目前最晚的一次
	merged := changes.MergeRollouts(items)
	for _, it := range merged { // 旧的在前
		at, err := time.Parse(time.RFC3339, it.At)
		if err != nil {
			continue
		}
		r := &followedRelease{workload: it.Entity.Key, detail: it.Detail, at: at.Truncate(time.Minute)}
		for _, e := range rows {
			if d := e.At.Sub(at); e.EntityKey == it.Entity.Key && d >= 0 && d <= changes.MergeWithin {
				r.ids = append(r.ids, e.ID)
			}
		}
		if before := last[r.workload]; before != nil {
			r.prev, before.next, before.nextAt = before.at, r, it.At
		}
		last[r.workload] = r
		if raw := stored[it.ID]; raw == "" || json.Unmarshal([]byte(raw), &r.check) != nil {
			continue
		}
		out = append(out, r)
	}
	slices.Reverse(out)
	return out
}

// advance 该算的算、该看好没好的看；changed = 要写回。查不到时 check 不动（下一轮再算）。后一版要先看完（followed 给的是新的在前）
func (r *followedRelease) advance(ctx context.Context, snap *cluster.ClusterSnapshot, stats *windowStats, now time.Time) (changed bool, err error) {
	if r.nextAt != "" && r.check.ReplacedAt == "" {
		r.check.ReplacedAt, changed = r.nextAt, true
	}
	judged, err := r.judgeDue(ctx, snap, stats, now)
	return r.followUp(snap, now) || judged || changed, err
}

// judgeDue 到了该算的时候就算一次
func (r *followedRelease) judgeDue(ctx context.Context, snap *cluster.ClusterSnapshot, stats *windowStats, now time.Time) (bool, error) {
	if end, ok := r.lateChance(); ok {
		return r.judge(ctx, snap, stats, end, now, true)
	}
	if r.check.Final {
		return false, nil
	}
	end, first := r.at.Add(Side), r.at.Add(VerdictMinDuration)
	if r.next != nil && r.next.at.Before(end) {
		end = r.next.at
	}
	switch {
	case end.Before(first): // 还没到看得出的时候又发了一版
		r.check.Final = true
		return true, nil
	case !now.Before(end.Add(ingestDelay)):
		if now.After(r.at.Add(Side + giveUpAfter)) {
			return false, nil
		}
		return r.judge(ctx, snap, stats, end, now, true)
	case !r.check.Judged && !now.Before(first.Add(ingestDelay)):
		return r.judge(ctx, snap, stats, first, now, false)
	}
	return false, nil
}

// judge 发布前一段与发布后 [at, end) 各查一次（发布前的查过就用存着的），逐个服务判
func (r *followedRelease) judge(ctx context.Context, snap *cluster.ClusterSnapshot, stats *windowStats, end, now time.Time, final bool) (bool, error) {
	ids := servicesBehind(snap, r.workload)
	next := model.ReleaseCheck{Judged: true, Final: final, ReplacedAt: r.check.ReplacedAt}
	swapped := r.swapped(snap)
	if next.Swapping = swapped.swapping; !swapped.doneAt.IsZero() {
		next.RolledOutAt = swapped.doneAt.Format(time.RFC3339)
	}
	if len(ids) > 0 {
		before := span{r.at.Add(-Side), r.at}
		if r.prev.After(before.from) { // 不越过前一版：再往前是另一版的数
			before.from = r.prev
		}
		after := span{r.at, end}
		for _, id := range ids {
			others := 0.0
			cmp := &model.ReleaseCompare{Status: model.ReleaseCompareOK}
			if had := r.service(id); had != nil && had.Compare != nil {
				cmp.Before, cmp.Lately, cmp.Verdict = had.Compare.Before, had.Compare.Lately, had.Compare.Verdict // 先看的那一次查过、判过的
				others = had.OthersPerMin
			}
			if cmp.Before == nil {
				w, err := stats.of(ctx, before, id)
				if err != nil {
					return false, err
				}
				cmp.Before = w
			}
			if v, known := stats.othersPerMinute(before, id); known {
				others = v
			}
			w, err := stats.of(ctx, after, id)
			if err != nil {
				return false, err
			}
			cmp.After = w
			cmp.After.Partial = end.Before(r.at.Add(Side))
			usual, recorded := usualAtRelease(r.detail, id.Name)
			if err := judgeCompare(cmp, usual, recorded, extraReads{
				lately: func() (*model.ReleaseWindow, error) {
					return stats.of(ctx, span{later(r.at.Add(-Lately), before.from), r.at}, id)
				},
				settled: func() (*model.ReleaseWindow, error) { return stats.of(ctx, swapped.span(r.at, end), id) },
				asUsual: usualFor(stats.usual, snap, id, r.at, now),
				gone: goneReads{
					steady: func() bool {
						v, known := stats.othersPerMinute(after, id)
						return known && snap.OTel != nil && steadyOthers(others, v, snap, now)
					},
					usual: func(w *model.ReleaseWindow) (float64, bool) {
						return stats.usual.QuietAt(aiops.ServiceKey(id.Namespace, id.Name, id.Env), r.at, end, now)
					},
				},
			}); err != nil {
				return false, err
			}
			next.Services = append(next.Services, model.CheckedService{Namespace: id.Namespace, Name: id.Name, Environment: id.Env, Compare: cmp, OthersPerMin: others})
		}
	}
	next.Services = withoutSilent(next.Services)
	r.check = next
	return true, nil
}

// swapped 这一版换到哪了：先看过换完时刻的用存着的；后面又发了一版的，快照里说的已经是那一版，用上一次看的
func (r *followedRelease) swapped(snap *cluster.ClusterSnapshot) swap {
	if at, err := time.Parse(time.RFC3339, r.check.RolledOutAt); err == nil {
		return swap{doneAt: at}
	}
	if r.next != nil {
		return swap{swapping: r.check.Swapping}
	}
	return swapOf(snap, r.workload, r.at)
}

// withoutSilent 同一个工作负载背后有几个服务名时，前后都没有请求的不算（多半是改名前的旧名字）
func withoutSilent(all []model.CheckedService) []model.CheckedService {
	silent := func(s model.CheckedService) bool { return s.Compare.Before.Requests+s.Compare.After.Requests == 0 }
	if !slices.ContainsFunc(all, func(s model.CheckedService) bool { return !silent(s) }) {
		return all
	}
	return slices.DeleteFunc(all, silent)
}

// service 存着的那一份里的这个服务；没有为 nil
func (r *followedRelease) service(id serviceresolve.TracedIdentity) *model.CheckedService {
	for i := range r.check.Services {
		if s := &r.check.Services[i]; s.Namespace == id.Namespace && s.Name == id.Name && s.Environment == id.Env {
			return s
		}
	}
	return nil
}

// lateChance 没来得及看就被后一版顶掉的，后一版说发布前就在变差、之后没有更差：坏多半是这一版带来的，回头把它看完（看到后一版看到的那一刻为止）
func (r *followedRelease) lateChance() (end time.Time, ok bool) {
	if !r.check.Final || r.check.Judged {
		return end, false
	}
	n := r.next
	for n != nil && n.check.Final && !n.check.Judged {
		n = n.next
	}
	if n == nil || !n.check.Judged {
		return end, false
	}
	for _, s := range n.check.Services {
		if s.Compare.Verdict.Status == model.ReleaseVerdictAlready {
			end, err := time.Parse(time.RFC3339, s.Compare.After.To)
			return end, err == nil
		}
	}
	return end, false
}

// superseded 后面有一版看过了、和这一版不一样了（变差、没有变差、只在换版时变差过、好了）。还没看完的、没来得及看的、请求太少看不出的、
// 「发布前就在变差、之后没有更差」的都不算：这一版的变差还在，不因为又发了一版就不提了
func (r *followedRelease) superseded(id serviceresolve.TracedIdentity) bool {
	for n := r.next; n != nil; n = n.next {
		s := n.service(id)
		if !n.check.Judged || s == nil || s.Compare == nil {
			continue
		}
		switch s.Compare.Verdict.Status {
		case model.ReleaseVerdictWorse, model.ReleaseVerdictNormal, model.ReleaseVerdictBlip, model.ReleaseVerdictBetter:
			return true
		}
	}
	return false
}

// followUp 变差了的、发布前就在变差的，看好了没有：拿快照里最近一段（apm.SnapshotWindow）比发布那时平时的上沿，不查库。
// 好过一次就定下来；后面有一版和它不一样了的不再看（superseded）
func (r *followedRelease) followUp(snap *cluster.ClusterSnapshot, now time.Time) (changed bool) {
	for i := range r.check.Services {
		s := &r.check.Services[i]
		if s.Now != "" && !s.Superseded && r.superseded(serviceresolve.TracedIdentity{Namespace: s.Namespace, Name: s.Name, Env: s.Environment}) {
			s.Superseded, changed = true, true
		}
	}
	if snap.OTel == nil || now.Sub(r.at) > FollowFor {
		return changed
	}
	if at := snap.OTel.APMServicesAt; !at.IsZero() && (at.Add(-apm.SnapshotWindow).Before(r.at) || now.Sub(at) > statsStaleAfter) {
		return changed // 这一段里还有发布前的请求，或 Station 取不到新的、给的还是以前的
	}
	for i := range r.check.Services {
		s := &r.check.Services[i]
		if s.Compare == nil || s.Superseded || s.Now == model.ReleaseRecovered {
			continue
		}
		state := nowVersus(s.Compare.Verdict, snap, *s)
		if state == s.Now {
			continue
		}
		if s.Now, changed = state, true; state == model.ReleaseRecovered {
			s.RecoveredAt = now.Format(time.RFC3339)
		}
	}
	return changed
}

// nowVersus 变差了的（没有时是发布前就在变差的）那几项，现在还高不高过当时的上沿；请求不够数时说不出。都没有为空串
func nowVersus(v *model.ReleaseVerdict, snap *cluster.ClusterSnapshot, s model.CheckedService) string {
	if v == nil || v.Status != model.ReleaseVerdictWorse && v.Status != model.ReleaseVerdictAlready {
		return ""
	}
	var now model.ReleaseWindow
	fillWindow(&now, snap.OTel.APMServices, serviceresolve.TracedIdentity{Namespace: s.Namespace, Name: s.Name, Env: s.Environment})
	if state, judged := goneNow(v, &now, apm.SnapshotWindow); judged && (state == model.ReleaseStillWorse || onlyGone(v)) {
		return state
	}
	if now.Requests < int64(VerdictMinRequests) {
		return model.ReleaseUnclear
	}
	for _, judged := range v.Metrics {
		for _, m := range verdictMetrics {
			if counts(v, judged) && m.name == judged.Metric && m.value(&now) > judged.High {
				return model.ReleaseStillWorse
			}
		}
	}
	return model.ReleaseRecovered
}

// onlyGone 变差的只有请求几乎没了这一项
func onlyGone(v *model.ReleaseVerdict) bool {
	return !slices.ContainsFunc(v.Metrics, func(m model.ReleaseVerdictMetric) bool { return m.Worse && m.Metric != metricRequests })
}

// counts 这一项要不要说：变差了的只说变差的那几项，只在换版时变差过的说那几项，其余说发布前就在变差的
func counts(v *model.ReleaseVerdict, m model.ReleaseVerdictMetric) bool {
	switch v.Status {
	case model.ReleaseVerdictWorse:
		return m.Worse
	case model.ReleaseVerdictBlip:
		return m.Blip
	}
	return m.Already
}

// servicesBehind 工作负载背后看得到请求的服务
func servicesBehind(snap *cluster.ClusterSnapshot, workloadKey string) []serviceresolve.TracedIdentity {
	namespace, typ, name := aiops.SplitEntityKey(workloadKey)
	kind, ok := workloadKinds[typ]
	if !ok {
		return nil
	}
	return serviceresolve.Of(snap).TracedIdentitiesOf(namespace, kind, name)
}
