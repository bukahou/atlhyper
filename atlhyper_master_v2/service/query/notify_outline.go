// atlhyper_master_v2/service/query/notify_outline.go
// 「现在会通知什么」：每一类事按每一档严重度、每个集群去问路由规则（与管道分发时同一个判断），去处相同的合成一条
package query

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/maintenance"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/notifier/channel"
	"AtlHyper/atlhyper_master_v2/notifier/routing"
	"AtlHyper/atlhyper_master_v2/notifier/silence"
)

// otherClusters 代表规则里没有单独提到的集群：规则对它们一视同仁，问一次就够
const otherClusters = ""

// GetNotifyOutline 现在什么事会通知、发到哪里
func (q *NotifyQuery) GetNotifyOutline(ctx context.Context) (*model.NotifyOutline, error) {
	policy, err := q.notify.Policy.Get(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := q.notify.Rules.List(ctx)
	if err != nil {
		return nil, err
	}
	receivers, err := q.notify.Receivers.List(ctx)
	if err != nil {
		return nil, err
	}
	smtp, err := q.notify.SMTP.Get(ctx)
	if err != nil {
		return nil, err
	}
	latest, err := q.notify.Deliveries.LatestByReceiver(ctx)
	if err != nil {
		return nil, err
	}
	clusters, err := q.clustersToAsk(ctx, rules)
	if err != nil {
		return nil, err
	}

	o := outliner{policy: policy, rules: rules, receivers: receivers, clusters: clusters, states: receiverStates(receivers, smtp, latest)}
	outline := o.outline()
	if last := latestDelivery(latest); last != nil {
		outline.LastDelivery = &model.NotifyOutlineDelivery{At: last.CreatedAt.UTC().Format(time.RFC3339), ReceiverName: last.ReceiverName, Status: last.Status}
	}
	if err := q.countQuiet(ctx, outline); err != nil {
		return nil, err
	}
	return outline, nil
}

// clustersToAsk 要分开问的集群：启用的规则里提到、又登记着的，各问一次；还有别的集群（或一个都没登记）时再加「其余」
func (q *NotifyQuery) clustersToAsk(ctx context.Context, rules []*database.NotifyRule) ([]string, error) {
	registered, err := q.notify.Clusters.List(ctx)
	if err != nil {
		return nil, err
	}
	named, others := []string{}, len(registered) == 0
	for _, c := range registered {
		if slices.ContainsFunc(rules, func(r *database.NotifyRule) bool { return r.Enabled && slices.Contains(r.ClusterIDs, c.ClusterID) }) {
			named = append(named, c.ClusterID)
		} else {
			others = true
		}
	}
	slices.Sort(named)
	if others {
		named = append(named, otherClusters)
	}
	return named, nil
}

func (q *NotifyQuery) countQuiet(ctx context.Context, outline *model.NotifyOutline) error {
	silences, err := q.ListNotifySilences(ctx, silence.StateActive)
	if err != nil {
		return err
	}
	windows, err := q.ListMaintenanceWindows(ctx)
	if err != nil {
		return err
	}
	outline.ActiveSilences = len(silences)
	for _, w := range windows {
		if w.State == maintenance.StateActive {
			outline.ActiveWindows++
		}
	}
	return nil
}

// outliner 一次算「现在会通知什么」要用的配置
type outliner struct {
	policy    *database.NotifyPolicy
	rules     []*database.NotifyRule
	receivers []*database.NotifyReceiver
	clusters  []string
	states    map[int64]model.NotifyOutlineReceiver
}

func (o outliner) outline() *model.NotifyOutline {
	out := &model.NotifyOutline{Topics: []model.NotifyOutlineTopic{}, Reaches: []model.NotifyReceiverRef{}}
	lost := false
	for _, s := range routing.LiveSources() {
		topic := model.NotifyOutlineTopic{Source: string(s.Source), On: routing.SourceEnabled(o.policy, s.Source), Paths: []model.NotifyOutlinePath{}}
		if topic.On {
			topic.Paths = o.paths(s)
		}
		for _, p := range topic.Paths {
			lost = lost || losesSome(p)
			if s.Source == alert.SourceIncident {
				out.Reaches = o.addReached(out.Reaches, p)
			}
		}
		out.Topics = append(out.Topics, topic)
	}
	switch {
	case !o.policy.IncidentAlertsEnabled:
		out.State = model.NotifyOutlineOff
	case len(out.Reaches) == 0:
		out.State = model.NotifyOutlineNone
	case lost:
		out.State = model.NotifyOutlinePartly
	default:
		out.State = model.NotifyOutlineOK
	}
	return out
}

// losesSome 该发的里有收不到的。停用着的接收人是自己关的，只要还有别人收得到就不算
func losesSome(p model.NotifyOutlinePath) bool {
	return p.Outcome == model.NotifyPathNobody || p.Outcome == model.NotifyPathCannotGet ||
		slices.ContainsFunc(p.Receivers, func(r model.NotifyOutlineReceiver) bool {
			return r.Problem != "" && r.Problem != model.NotifyReceiverDisabled
		})
}

func (o outliner) addReached(reached []model.NotifyReceiverRef, p model.NotifyOutlinePath) []model.NotifyReceiverRef {
	for _, r := range p.Receivers {
		if r.Gets && !slices.ContainsFunc(reached, func(x model.NotifyReceiverRef) bool { return x.ID == r.ID }) {
			reached = append(reached, model.NotifyReceiverRef{ID: r.ID, Name: r.Name, Type: r.Type, Enabled: true})
		}
	}
	return reached
}

// paths 一类事的几条去处：同一个集群里去处相同的几档严重度合在一起，再把几个集群里一模一样的合起来
func (o outliner) paths(s routing.SourceSeverities) []model.NotifyOutlinePath {
	merged := []model.NotifyOutlinePath{}
	for _, cluster := range o.clusters {
		for _, p := range o.clusterPaths(s, cluster) {
			i := slices.IndexFunc(merged, func(m model.NotifyOutlinePath) bool { return sameWay(m, p) && slices.Equal(m.Severities, p.Severities) })
			if i < 0 {
				merged = append(merged, p)
				i = len(merged) - 1
			}
			addWhy(&merged[i], p)
			if cluster == otherClusters {
				merged[i].OtherClusters = true
			} else {
				merged[i].ClusterIDs = append(merged[i].ClusterIDs, cluster)
			}
		}
	}
	for i := range merged {
		// 每个集群都走这一条：不用再点名
		if n := len(merged[i].ClusterIDs); n == len(o.clusters) || (merged[i].OtherClusters && n == len(o.clusters)-1) {
			merged[i].ClusterIDs, merged[i].OtherClusters = []string{}, false
		}
	}
	slices.SortStableFunc(merged, func(a, b model.NotifyOutlinePath) int {
		return alert.Severity(b.Severities[0]).Rank() - alert.Severity(a.Severities[0]).Rank()
	})
	return merged
}

func (o outliner) clusterPaths(s routing.SourceSeverities, cluster string) []model.NotifyOutlinePath {
	var paths []model.NotifyOutlinePath
	for _, severity := range s.Severities {
		p := o.path(routing.Target{ClusterID: cluster, Source: s.Source, Severity: severity})
		i := slices.IndexFunc(paths, func(x model.NotifyOutlinePath) bool { return sameWay(x, p) })
		if i < 0 {
			paths = append(paths, p)
			i = len(paths) - 1
		}
		addWhy(&paths[i], p)
		paths[i].Severities = append(paths[i].Severities, string(severity))
	}
	return paths
}

// sameWay 去处是不是同一条：发不发、发给谁都一样。命中的是不是同一条规则不管：读的人只关心送到哪里
func sameWay(a, b model.NotifyOutlinePath) bool {
	return a.Outcome == b.Outcome && slices.Equal(a.Receivers, b.Receivers)
}

// addWhy 合到一条里的几档各是哪条规则（或策略）定的，都记下
func addWhy(to *model.NotifyOutlinePath, from model.NotifyOutlinePath) {
	to.ByPolicy = to.ByPolicy || from.ByPolicy
	for _, r := range from.Rules {
		if !slices.Contains(to.Rules, r) {
			to.Rules = append(to.Rules, r)
		}
	}
}

func (o outliner) path(target routing.Target) model.NotifyOutlinePath {
	decision := routing.Route(o.policy, o.rules, o.receivers, target)
	p := model.NotifyOutlinePath{Severities: []string{}, ClusterIDs: []string{}, Rules: []model.NotifyRuleRef{}, Receivers: []model.NotifyOutlineReceiver{}}
	if decision.Rule != nil {
		p.Rules = append(p.Rules, model.NotifyRuleRef{ID: decision.Rule.ID, Name: decision.Rule.Name})
	} else {
		p.ByPolicy = true
	}
	if decision.BelowMinSeverity {
		p.Outcome = model.NotifyPathBelowMin
		return p
	}
	gets := false
	for _, r := range decision.Receivers {
		state := o.states[r.ID]
		gets = gets || state.Gets
		p.Receivers = append(p.Receivers, state)
	}
	// 收得到的在前；同一批人先后一致，合并时才认得出是同一条
	slices.SortFunc(p.Receivers, func(a, b model.NotifyOutlineReceiver) int {
		if a.Gets != b.Gets {
			return cmp.Compare(b2i(b.Gets), b2i(a.Gets))
		}
		return cmp.Compare(a.ID, b.ID)
	})
	switch {
	case gets:
		p.Outcome = model.NotifyPathSends
	case len(p.Receivers) > 0:
		p.Outcome = model.NotifyPathCannotGet
	case decision.Rule != nil && len(decision.Rule.ReceiverIDs) == 0:
		p.Outcome = model.NotifyPathMuted
	default:
		p.Outcome = model.NotifyPathNobody
	}
	return p
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// receiverStates 每个接收人现在收不收得到。配没配齐问的是真正发送时用的那一个（channel.NewReceiverNotifier）
func receiverStates(receivers []*database.NotifyReceiver, smtp *database.NotifySMTP, latest []*database.NotifyDelivery) map[int64]model.NotifyOutlineReceiver {
	failed := map[int64]bool{}
	for _, d := range latest {
		failed[d.ReceiverID] = d.Status == database.NotifyDeliveryFailed || d.Status == database.NotifyDeliveryAbandoned
	}
	states := make(map[int64]model.NotifyOutlineReceiver, len(receivers))
	for _, r := range receivers {
		ref := convert.NotifyReceiverRef(r)
		state := model.NotifyOutlineReceiver{ID: ref.ID, Name: ref.Name, Type: ref.Type, Problem: receiverProblem(r, smtp)}
		state.Gets = state.Problem == ""
		if state.Gets && failed[r.ID] {
			state.Problem = model.NotifyReceiverLastFailed
		}
		states[r.ID] = state
	}
	return states
}

func receiverProblem(r *database.NotifyReceiver, smtp *database.NotifySMTP) string {
	if !r.Enabled {
		return model.NotifyReceiverDisabled
	}
	_, err := channel.NewReceiverNotifier(r, smtp)
	switch {
	case err == nil:
		return ""
	case errors.Is(err, channel.ErrWebhookMissing):
		return model.NotifyReceiverNoWebhook
	case errors.Is(err, channel.ErrRecipientsMissing):
		return model.NotifyReceiverNoRecipients
	case errors.Is(err, channel.ErrSMTPNotConfigured):
		return model.NotifyReceiverNoSMTP
	default:
		return model.NotifyReceiverUnsupported
	}
}

func latestDelivery(rows []*database.NotifyDelivery) *database.NotifyDelivery {
	var last *database.NotifyDelivery
	for _, d := range rows {
		if d.ReceiverID != 0 && (last == nil || d.CreatedAt.After(last.CreatedAt)) {
			last = d
		}
	}
	return last
}
