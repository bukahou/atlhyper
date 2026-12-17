package errorgroups

import (
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 分法加命名空间与环境（第 4 版）之后，库里、告警条件里、旧链接里还有按第 3 版记下的指纹（旧指纹）。
// 按旧指纹认的一种 = 现在分组键去掉命名空间与环境后相同的那几种合起来（LegacyFingerprint 相同）。

// groupRef 指纹认出的一种：分组键与库里那一行（刚出现、还没进库时为 nil）。
// Legacy = 这是旧指纹：查次数与样例时不按命名空间与环境筛，几种合起来算
type groupRef struct {
	key    apm.ErrorGroupKey
	stored *database.ErrorGroup
	legacy bool
}

// keyOf 库里一行的分组键
func keyOf(g *database.ErrorGroup) apm.ErrorGroupKey {
	return apm.ErrorGroupKey{Service: g.Service, Namespace: g.Namespace, Environment: g.Environment, ErrorType: g.ErrorType,
		Operation: g.Operation, Peer: g.Peer, Class: g.Class}
}

// isLegacyRow 分法改之前记下的一行（它的指纹就是旧指纹）
func isLegacyRow(g *database.ErrorGroup) bool {
	return g != nil && g.LegacyFingerprint == ""
}

// lookupKey 指纹 → 哪一种：先看库里；库里没有时看是不是某几种的旧指纹（分法改之前那一行已过保留期）；
// 再从这段时间的列表里找（刚出现、还没刷新进库的；与列表页同一个查询、同一份缓存）
func (s *Service) lookupKey(ctx context.Context, clusterID, fp string, from, to time.Time) (groupRef, error) {
	st, found, err := s.repo.GetGroup(ctx, clusterID, fp)
	if err != nil {
		return groupRef{}, fmt.Errorf("读错误种类: %w", err)
	}
	if found {
		return groupRef{key: keyOf(st), stored: st, legacy: isLegacyRow(st)}, nil
	}
	next, err := s.repo.ListSuccessors(ctx, clusterID, fp, 1)
	if err != nil {
		return groupRef{}, fmt.Errorf("读旧指纹分成的几种: %w", err)
	}
	if len(next) > 0 {
		key := keyOf(next[0])
		key.Environment = ""
		return groupRef{key: key, legacy: true}, nil
	}
	if parent, found, err := s.splitParent(ctx, clusterID, fp); err != nil {
		return groupRef{}, err
	} else if found {
		return groupRef{key: keyOf(parent)}, nil
	}
	rules := rulesFor(from, to)
	res, err := s.query.errorGroups(ctx, clusterID, command.QueryTracesParams{
		TimeWindow: windowParams(from, to), Series: true, BaselineDays: baselineDaysFor(rules), Samples: 1, Limit: maxListGroups,
	}, pageCacheTTL)
	if err != nil {
		return groupRef{}, err
	}
	for i := range res.Groups {
		g := &res.Groups[i]
		switch fp {
		case Fingerprint(g.ErrorGroupKey):
			return groupRef{key: g.ErrorGroupKey}, nil
		case LegacyFingerprint(g.ErrorGroupKey):
			key := g.ErrorGroupKey
			key.Environment = ""
			return groupRef{key: key, legacy: true}, nil
		}
		// 拆之前那一种（异常类型为空）这段时间全分出去了、库里也还没记下
		if k, ok := splitKey(g); ok {
			switch fp {
			case Fingerprint(k):
				return groupRef{key: k}, nil
			case LegacyFingerprint(k):
				k.Environment = ""
				return groupRef{key: k, legacy: true}, nil
			}
		}
	}
	return groupRef{}, model.ErrErrorGroupNotFound
}

// groupParams 只查这一种的参数：按命名空间与环境精确到一种；旧指纹不筛这两项，几种都取回来（合起来算）
func (r groupRef) groupParams(p command.QueryTracesParams) command.QueryTracesParams {
	p.Service, p.Operation, p.ErrorType, p.Peer, p.Class, p.Group = r.key.Service, r.key.Operation, r.key.ErrorType, r.key.Peer, r.key.Class, true
	if r.legacy {
		p.Limit = maxSuccessors
		return p
	}
	env := r.key.Environment
	p.Namespace, p.Env, p.Limit = r.key.Namespace, &env, 1
	return p
}

// pick 查回来的几种里属于这一种的：精确的一种取那一行；旧指纹把旧指纹相同的几种合成一行（键取 r.key）。没有时 ok = false
func (r groupRef) pick(groups []apm.ErrorGroupStat) (apm.ErrorGroupStat, bool) {
	if !r.legacy {
		for _, g := range groups {
			if g.ErrorGroupKey == r.key {
				return g, true
			}
		}
		if len(groups) == 1 { // 旧版 Agent 不按命名空间与环境分：环境为空、命名空间随手取一个
			return groups[0], true
		}
		return apm.ErrorGroupStat{}, false
	}
	legacy := LegacyFingerprint(r.key)
	var out apm.ErrorGroupStat
	found := false
	var top int64 = -1
	for _, g := range groups {
		if LegacyFingerprint(g.ErrorGroupKey) != legacy {
			continue
		}
		if !found {
			out = apm.ErrorGroupStat{ErrorGroupKey: r.key, FirstAt: g.FirstAt, LastAt: g.LastAt, Samples: []apm.ErrorSample{}}
			found = true
		}
		out.Count += g.Count
		out.Traces += g.Traces
		if g.FirstAt.Before(out.FirstAt) {
			out.FirstAt = g.FirstAt
		}
		if g.LastAt.After(out.LastAt) {
			out.LastAt = g.LastAt
		}
		if g.Count > top { // 状态码、方法取次数最多的那一种的
			top, out.StatusCode, out.Method = g.Count, g.StatusCode, g.Method
		}
		if len(g.Buckets) > len(out.Buckets) {
			out.Buckets = append(out.Buckets, make([]int64, len(g.Buckets)-len(out.Buckets))...)
		}
		for i, n := range g.Buckets {
			out.Buckets[i] += n
		}
		out.Samples = append(out.Samples, g.Samples...)
	}
	slices.SortStableFunc(out.Samples, func(a, b apm.ErrorSample) int { return b.Timestamp.Compare(a.Timestamp) })
	return out, found
}

// baselineOf 过去同一时段的次数：精确的一种按键取；旧指纹把旧指纹相同的几种加起来
func (r groupRef) baselineOf(baseline []apm.ErrorGroupBaseline) int64 {
	var n int64
	legacy := LegacyFingerprint(r.key)
	for _, b := range baseline {
		if b.ErrorGroupKey == r.key || r.legacy && LegacyFingerprint(b.ErrorGroupKey) == legacy {
			n += b.Count
		}
	}
	return n
}

// fingerprint 页面与链接用的指纹：旧指纹那一种仍是旧指纹
func (r groupRef) fingerprint() string {
	if r.legacy {
		return LegacyFingerprint(r.key)
	}
	return Fingerprint(r.key)
}

// requestCounter 一个服务这段时间的入口请求数：按（命名空间，服务名，环境）；旧版 Agent 只给按服务名的
type requestCounter struct {
	byService map[[3]string]int64
	byName    map[string]int64
}

func requestsOf(res *apm.ErrorGroupsResult) requestCounter {
	c := requestCounter{byName: res.ServiceRequests}
	if res.ServiceEnvRequests != nil {
		c.byService = make(map[[3]string]int64, len(res.ServiceEnvRequests))
		for _, r := range res.ServiceEnvRequests {
			c.byService[[3]string{r.Namespace, r.Service, r.Environment}] += r.Count
		}
	}
	return c
}

// of 这一种错误所在服务的入口请求数；legacy（几个命名空间 / 环境合起来的一种）按服务名合计
func (c requestCounter) of(k apm.ErrorGroupKey, legacy bool) int64 {
	if c.byService == nil || legacy {
		return c.byName[k.Service]
	}
	return c.byService[[3]string{k.Namespace, k.Service, k.Environment}]
}

// splitInto 这一种现在分成的几种（详情里列出来，点过去看各自的）与怎么分的：旧指纹那一种按命名空间与环境分成的；
// 异常类型为空的那一种按日志里的异常类型分出去的。都不是或还没分出来时为空
func (s *Service) splitInto(ctx context.Context, clusterID string, r groupRef) ([]model.ErrorGroupRef, string) {
	out := []model.ErrorGroupRef{}
	var next []*database.ErrorGroup
	var err error
	by := ""
	switch {
	case r.legacy:
		by = model.ErrorSplitByNamespaceEnv
		next, err = s.repo.ListSuccessors(ctx, clusterID, LegacyFingerprint(r.key), maxSuccessors)
	case r.key.ErrorType == "":
		by = model.ErrorSplitByExceptionType
		next, err = s.splitRows(ctx, clusterID, Fingerprint(r.key), maxSuccessors)
	default:
		return out, ""
	}
	if err != nil {
		log.Warn("读这一种分成的几种失败", "cluster", clusterID, "err", err)
		return out, ""
	}
	for _, g := range next {
		out = append(out, model.ErrorGroupRef{Fingerprint: g.Fingerprint, Service: g.Service, Namespace: g.Namespace, Environment: g.Environment, ErrorType: g.ErrorType})
	}
	if len(out) == 0 {
		by = ""
	}
	return out, by
}
