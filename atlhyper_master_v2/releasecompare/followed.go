package releasecompare

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/apmwindow"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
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
	next     time.Time // 后一版的那一分钟；没有为零值
	nextAt   string    // 后一版的时刻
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
			r.prev, before.next, before.nextAt = before.at, r.at, it.At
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

// advance 该算的算、该看好没好的看；changed = 要写回。查不到时 check 不动（下一轮再算）
func (r *followedRelease) advance(ctx context.Context, snap *cluster.ClusterSnapshot, stats *windowStats, now time.Time) (changed bool, err error) {
	if r.nextAt != "" && r.check.ReplacedAt == "" {
		r.check.ReplacedAt, changed = r.nextAt, true
	}
	judged, err := r.judgeDue(ctx, snap, stats, now)
	return r.followUp(snap, now) || judged || changed, err
}

// judgeDue 到了该算的时候就算一次
func (r *followedRelease) judgeDue(ctx context.Context, snap *cluster.ClusterSnapshot, stats *windowStats, now time.Time) (bool, error) {
	if r.check.Final {
		return false, nil
	}
	end, first := r.at.Add(Side), r.at.Add(VerdictMinDuration)
	if !r.next.IsZero() && r.next.Before(end) {
		end = r.next
	}
	switch {
	case end.Before(first): // 还没到看得出的时候又发了一版
		r.check.Final = true
		return true, nil
	case !now.Before(end.Add(ingestDelay)):
		if now.After(r.at.Add(Side + giveUpAfter)) {
			return false, nil
		}
		return r.judge(ctx, snap, stats, end, true)
	case !r.check.Judged && !now.Before(first.Add(ingestDelay)):
		return r.judge(ctx, snap, stats, first, false)
	}
	return false, nil
}

// judge 发布前一段与发布后 [at, end) 各查一次（发布前的查过就用存着的），逐个服务判
func (r *followedRelease) judge(ctx context.Context, snap *cluster.ClusterSnapshot, stats *windowStats, end time.Time, final bool) (bool, error) {
	ids := servicesBehind(snap, r.workload)
	next := model.ReleaseCheck{Judged: true, Final: final, ReplacedAt: r.check.ReplacedAt}
	if len(ids) > 0 {
		before := span{r.at.Add(-Side), r.at}
		if r.prev.After(before.from) { // 不越过前一版：再往前是另一版的数
			before.from = r.prev
		}
		after := span{r.at, end}
		for _, id := range ids {
			cmp := &model.ReleaseCompare{Status: model.ReleaseCompareOK, Before: r.storedBefore(id)}
			if cmp.Before == nil {
				w, err := stats.of(ctx, before, id)
				if err != nil {
					return false, err
				}
				cmp.Before = w
			}
			w, err := stats.of(ctx, after, id)
			if err != nil {
				return false, err
			}
			cmp.After = w
			cmp.After.Partial = end.Before(r.at.Add(Side))
			usual, recorded := usualAtRelease(r.detail, id.Name)
			cmp.Verdict = verdictOf(cmp.After, usual, recorded)
			next.Services = append(next.Services, model.CheckedService{Namespace: id.Namespace, Name: id.Name, Environment: id.Env, Compare: cmp})
		}
	}
	next.Services = withoutSilent(next.Services)
	r.check = next
	return true, nil
}

// withoutSilent 同一个工作负载背后有几个服务名时，前后都没有请求的不算（多半是改名前的旧名字）
func withoutSilent(all []model.CheckedService) []model.CheckedService {
	silent := func(s model.CheckedService) bool { return s.Compare.Before.Requests+s.Compare.After.Requests == 0 }
	if !slices.ContainsFunc(all, func(s model.CheckedService) bool { return !silent(s) }) {
		return all
	}
	return slices.DeleteFunc(all, silent)
}

// storedBefore 先看的那一次已经查过的发布前一段
func (r *followedRelease) storedBefore(id serviceresolve.TracedIdentity) *model.ReleaseWindow {
	for _, s := range r.check.Services {
		if s.Namespace == id.Namespace && s.Name == id.Name && s.Environment == id.Env && s.Compare != nil {
			return s.Compare.Before
		}
	}
	return nil
}

// followUp 变差了的看好了没有：拿快照里最近一段（apm.SnapshotWindow）比发布那时平时的上沿，不查库。
// 好过一次就定下来；后一版顶掉的不再看（现在怎么样归后一版说）
func (r *followedRelease) followUp(snap *cluster.ClusterSnapshot, now time.Time) (changed bool) {
	if r.check.ReplacedAt != "" || snap.OTel == nil || now.Sub(r.at) > FollowFor {
		return false
	}
	if at := snap.OTel.APMServicesAt; !at.IsZero() && (at.Add(-apm.SnapshotWindow).Before(r.at) || now.Sub(at) > statsStaleAfter) {
		return false // 这一段里还有发布前的请求，或 Station 取不到新的、给的还是以前的
	}
	for i := range r.check.Services {
		s := &r.check.Services[i]
		if s.Compare == nil || s.Now == model.ReleaseRecovered {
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

// nowVersus 判成变差的那几项，现在还高不高过当时的上沿；请求不够数时说不出。没有变差为空串
func nowVersus(v *model.ReleaseVerdict, snap *cluster.ClusterSnapshot, s model.CheckedService) string {
	if v == nil || v.Status != model.ReleaseVerdictWorse {
		return ""
	}
	var now model.ReleaseWindow
	fillWindow(&now, snap.OTel.APMServices, serviceresolve.TracedIdentity{Namespace: s.Namespace, Name: s.Name, Env: s.Environment})
	if now.Requests < int64(VerdictMinRequests) {
		return model.ReleaseUnclear
	}
	for _, judged := range v.Metrics {
		for _, m := range verdictMetrics {
			if judged.Worse && m.name == judged.Metric && m.after(&now) > judged.High {
				return model.ReleaseStillWorse
			}
		}
	}
	return model.ReleaseRecovered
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

type span struct{ from, to time.Time }

type apmRow = apm.APMService

// errNoMoreQueries 这一轮查够了，下一轮接着
var errNoMoreQueries = errors.New("这一轮查够了")

// windowStats 一轮里按时间窗查服务统计：一次查出这一段里所有服务，同一段只查一次；一条一条来
type windowStats struct {
	apm         apmwindow.Querier
	clusterID   string
	left, asked int
	got         map[span][]apmRow
}

func (s *windowStats) of(ctx context.Context, w span, id serviceresolve.TracedIdentity) (*model.ReleaseWindow, error) {
	out := &model.ReleaseWindow{From: w.from.Format(time.RFC3339), To: w.to.Format(time.RFC3339)}
	rows, ok := s.got[w]
	if !ok {
		if s.left <= 0 {
			return nil, errNoMoreQueries
		}
		s.left, s.asked = s.left-1, s.asked+1
		var err error
		if rows, err = apmwindow.Services(ctx, s.apm, s.clusterID, command.TimeWindow{StartTime: out.From, EndTime: out.To}, 0); err != nil {
			return nil, err
		}
		s.got[w] = rows
	}
	fillWindow(out, rows, id)
	return out, nil
}
