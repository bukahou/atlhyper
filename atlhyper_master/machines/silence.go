package machines

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

// 多久没有声音：看的是主控最近一次收下它的数据。主控自己停着、那个集群的 Station 没有来取的那一段收不到是我们的事，
// 不算在它头上：都从重新接得上的时刻算起。

const (
	// SilentAfter 多久没有数据算没有声音
	SilentAfter = 5 * time.Minute
	// togetherWithin 前后相隔这么久之内停下来的几台，算同一件事（多半是网络或入口）
	togetherWithin = 90 * time.Second
	// quietEnough 一台到了时候，别的几台与它同时停下来、已经安静了这么久的，不等到时候就一起算
	quietEnough = 2 * time.Minute
	judgeEvery  = 10 * time.Second
)

// Episode 一起没有声音：一台，或同时停下来的几台。平时会关机的不在里面
type Episode struct {
	ClusterID string
	Lead      string    // 领头那台的名字；这一起从头到尾不变
	Since     time.Time // 最早的那一台从什么时候起
	Silent    []Machine // 现在还没有声音的，按名字排
	// All 这个集群外面的机器（不算平时会关机的）现在全都没有声音，而且不止一台
	All bool
}

// Episodes 现在没有声音的几起
func (s *Service) Episodes() []Episode {
	all := s.registry.list("")
	watched, names := map[string]int{}, map[string]string{}
	byLead := map[string]*Episode{}
	var order []string
	for _, m := range all {
		names[m.ID] = m.Name
		if !m.SometimesOff {
			watched[m.ClusterID]++
		}
	}
	for _, m := range all {
		if m.SilentSince.IsZero() || !m.backAt.IsZero() || m.SometimesOff {
			continue
		}
		e := byLead[m.lead]
		if e == nil {
			// 领头的那台已经拿掉了：换成剩下的里面名字最前的
			e = &Episode{ClusterID: m.ClusterID, Lead: cmp.Or(names[m.lead], m.Name), Since: m.SilentSince}
			byLead[m.lead], order = e, append(order, m.lead)
		}
		e.Silent = append(e.Silent, m)
		if m.SilentSince.Before(e.Since) {
			e.Since = m.SilentSince
		}
	}
	out := make([]Episode, 0, len(order))
	for _, lead := range order {
		e := byLead[lead]
		e.All = len(e.Silent) > 1 && len(e.Silent) == watched[e.ClusterID]
		out = append(out, *e)
	}
	return out
}

// judgeSilences 看一遍：到了时候的记下从什么时候起，又收到数据的记下到什么时候止
func (s *Service) judgeSilences(ctx context.Context) {
	now := s.now()
	quiet := map[string][]Machine{} // 集群 → 还没算没有声音、已经安静了一阵的，早停的在前
	for _, m := range s.registry.list("") {
		switch {
		case !m.backAt.IsZero():
			s.endSilence(ctx, m)
		case m.SilentSince.IsZero() && !m.LastSeenAt.IsZero():
			if since, ok := s.quietSince(m); ok && now.Sub(since) >= quietEnough {
				m.SilentSince = since
				quiet[m.ClusterID] = append(quiet[m.ClusterID], m)
			}
		}
	}
	for cluster, list := range quiet {
		slices.SortFunc(list, func(a, b Machine) int {
			return cmp.Or(a.SilentSince.Compare(b.SilentSince), strings.Compare(a.Name, b.Name))
		})
		s.beginSilences(ctx, cluster, list, now)
	}
}

// quietSince 从什么时候起没有数据：最近一次收到，与从什么时候起一直接得上，取晚的。现在接不上时说不出来
func (s *Service) quietSince(m Machine) (time.Time, bool) {
	open, ok := s.intake.relay.openSince(m.ClusterID)
	if !ok {
		return time.Time{}, false
	}
	if m.LastSeenAt.After(open) {
		return m.LastSeenAt, true
	}
	return open, true
}

// beginSilences list（早停的在前）里到了时候的开始算；与它同时停下来的不等到时候，归在同一起下面。平时会关机的各记各的
func (s *Service) beginSilences(ctx context.Context, cluster string, list []Machine, now time.Time) {
	type group struct {
		lead  string
		since time.Time
	}
	var groups []group
	for _, m := range s.registry.list(cluster) {
		if !m.SilentSince.IsZero() && m.backAt.IsZero() && !m.SometimesOff {
			groups = append(groups, group{m.lead, m.SilentSince})
		}
	}
	for _, m := range list {
		due, lead := now.Sub(m.SilentSince) >= SilentAfter, m.ID
		if !m.SometimesOff {
			i := slices.IndexFunc(groups, func(g group) bool { return g.since.Sub(m.SilentSince).Abs() <= togetherWithin })
			switch {
			case i >= 0:
				due, lead = true, groups[i].lead
			case due:
				groups = append(groups, group{lead, m.SilentSince})
			}
		}
		if !due {
			continue
		}
		if err := s.registry.repo.BeginSilence(ctx, m.ID, lead, m.SilentSince); err != nil {
			log.Warn("没记下机器没有声音，稍后再记", "machine", m.Name, "err", err)
			continue
		}
		_, _ = s.registry.change(m.ID, func(kept *Machine) { kept.SilentSince, kept.lead, kept.backAt = m.SilentSince, lead, time.Time{} })
		s.silences.forget(m.ID)
		log.Info("外面的机器没有声音了", "cluster", cluster, "machine", m.Name, "since", m.SilentSince, "sometimesOff", m.SometimesOff)
	}
}

func (s *Service) endSilence(ctx context.Context, m Machine) {
	if err := s.registry.repo.EndSilence(ctx, m.ID, m.backAt); err != nil {
		log.Warn("没记下机器又有声音了，稍后再记", "machine", m.Name, "err", err)
		return
	}
	_, _ = s.registry.change(m.ID, func(kept *Machine) { kept.SilentSince, kept.lead, kept.backAt = time.Time{}, "", time.Time{} })
	s.silences.forget(m.ID)
	log.Info("外面的机器又有声音了", "cluster", m.ClusterID, "machine", m.Name, "silentFor", m.backAt.Sub(m.SilentSince).Round(time.Second))
}
