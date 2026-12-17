package snapshot

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
)

const (
	// serviceWorkloadKeep 记多久：与页面能选的最长时间段一致，超过这么久没在链路里见到的忘掉
	serviceWorkloadKeep = apm.ServiceWorkloadWindow
	// serviceWorkloadRetry 启动时查最近 7 天失败后，隔多久再试
	serviceWorkloadRetry = 10 * time.Minute
	// serviceWorkloadSeedTimeout 查最近 7 天的超时（只在启动与失败重试时查）
	serviceWorkloadSeedTimeout = 30 * time.Second
)

type serviceKey struct{ namespace, service, env string }

// serviceWorkloadMemory 链路服务（命名空间，服务名，环境）→ 采集器标的 Deployment 与它的 K8s 命名空间：启动时查一次最近 7 天，之后每轮合进最近 15 分钟的服务列表，
// 7 天没见过的忘掉；随快照带给 Master，服务闲下来（不在最近 15 分钟的列表里）时服务名对应规则照样认得出。
// 只在 OTel 刷新的那一个 goroutine 里用
type serviceWorkloadMemory struct {
	repo    repository.ServiceWorkloadRepository // nil 时只记每轮的
	seen    map[serviceKey]apm.ServiceWorkload
	seeded  bool
	triedAt time.Time
}

func newServiceWorkloadMemory(repo repository.ServiceWorkloadRepository) *serviceWorkloadMemory {
	return &serviceWorkloadMemory{repo: repo, seen: map[serviceKey]apm.ServiceWorkload{}}
}

// observe 合进这一轮服务列表里标了 Deployment 的（以它为准），需要时先查最近 7 天；返回按命名空间、服务名排序的列表，没有时为 nil
func (m *serviceWorkloadMemory) observe(ctx context.Context, now time.Time, services []apm.APMService) []apm.ServiceWorkload {
	if m.repo != nil && !m.seeded && (m.triedAt.IsZero() || now.Sub(m.triedAt) >= serviceWorkloadRetry) {
		m.triedAt = now
		seedCtx, cancel := context.WithTimeout(ctx, serviceWorkloadSeedTimeout)
		rows, err := m.repo.ListServiceWorkloads(seedCtx, serviceWorkloadKeep)
		cancel()
		if err != nil {
			log.Warn("查最近 7 天的服务与 Deployment 对应失败，只记之后见到的", "retryAfter", serviceWorkloadRetry.String(), "err", err)
		} else {
			m.seeded = true
			for _, w := range rows {
				k := serviceKey{w.Namespace, w.Service, w.Environment}
				if cur, ok := m.seen[k]; !ok || w.LastSeen.After(cur.LastSeen) {
					m.seen[k] = w
				}
			}
			log.Info("已查最近 7 天的服务与 Deployment 对应", "services", len(rows))
		}
	}
	for _, a := range services {
		if a.Workload != "" {
			m.seen[serviceKey{a.Namespace, a.Name, a.Environment}] = apm.ServiceWorkload{Namespace: a.Namespace, Service: a.Name, Environment: a.Environment,
				K8sNamespace: a.K8sNamespace, Workload: a.Workload, LastSeen: now.UTC()}
		}
	}
	var out []apm.ServiceWorkload
	for k, w := range m.seen {
		if now.Sub(w.LastSeen) > serviceWorkloadKeep {
			delete(m.seen, k)
			continue
		}
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		if out[i].Service != out[j].Service {
			return out[i].Service < out[j].Service
		}
		return out[i].Environment < out[j].Environment
	})
	return out
}
