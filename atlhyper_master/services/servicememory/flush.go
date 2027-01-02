package servicememory

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/apm"
)

const (
	// flushInterval 多久写一次库
	flushInterval = time.Minute
	// stopFlushTimeout 停机时最后一次写库最多等多久
	stopFlushTimeout = 10 * time.Second
)

// Start 见 Memory：读回失败时从空的开始（Agent 带着最近 7 天的，之后写库是逐行覆盖，不丢库里已有的行）
func (m *memory) Start(ctx context.Context) {
	rows, err := m.repo.ListAll(ctx)
	if err != nil {
		log.Error("读回链路服务名与 Deployment 的对应失败，从空的开始", "err", err)
	} else {
		m.mu.Lock()
		for i := range rows {
			stored := rows[i]
			k := rowKey{stored.ClusterID, stored.Namespace, stored.Service, stored.Environment}
			m.entries[k] = &entry{deployment: stored.Deployment, k8sNamespace: stored.K8sNamespace, lastSeen: stored.LastSeen, confirmedAt: stored.ConfirmedAt, stored: &stored}
		}
		m.mu.Unlock()
		log.Info("已读回链路服务名与 Deployment 的对应", "rows", len(rows))
	}
	m.loadKnownEnvs(ctx)

	m.stop, m.done = make(chan struct{}), make(chan struct{})
	go m.flushLoop()
}

// Stop 见 Memory
func (m *memory) Stop() {
	if m.stop == nil {
		return
	}
	close(m.stop)
	<-m.done
	ctx, cancel := context.WithTimeout(context.Background(), stopFlushTimeout)
	defer cancel()
	if err := m.flush(ctx); err != nil {
		log.Error("停机时写服务名对应失败，这一分钟内的变化没写进库", "err", err)
	}
}

func (m *memory) flushLoop() {
	defer close(m.done)
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), flushInterval)
			if err := m.flush(ctx); err != nil {
				log.Error("写服务名对应失败，下一分钟重试", "err", err)
			}
			cancel()
		}
	}
}

// flush 把内存里的变化写进库：先删忘掉的，再写有变化的；很久没确认的先从内存里去掉、同批删。
// 失败的部分留在内存里，下一次重试
func (m *memory) flush(ctx context.Context) error {
	m.mu.Lock()
	now := m.now().UTC()
	for k, e := range m.entries {
		if now.Sub(e.confirmedAt) > abandonAfter {
			delete(m.entries, k)
			m.removed[k] = struct{}{}
		}
	}
	deletes := make([]database.TracedServiceWorkloadKey, 0, len(m.removed))
	for k := range m.removed {
		deletes = append(deletes, database.TracedServiceWorkloadKey{ClusterID: k.cluster, Namespace: k.namespace, Service: k.service, Environment: k.env})
	}
	var upserts []database.TracedServiceWorkload
	for k, e := range m.entries {
		if e.needsWrite() {
			upserts = append(upserts, e.row(k))
		}
	}
	purge := now.Sub(m.purgedAt) >= persistStep
	envUpserts := m.knownEnvsToWrite()
	m.mu.Unlock()

	if err := m.repo.UpsertKnownEnvs(ctx, storable(envUpserts, func(k database.KnownServiceEnv) (string, string) { return k.ClusterID, k.Service })); err != nil {
		return fmt.Errorf("写见过的服务环境 %d 行: %w", len(envUpserts), err)
	}
	m.mu.Lock()
	m.markKnownEnvsWritten(envUpserts)
	m.mu.Unlock()

	if err := m.repo.Delete(ctx, deletes); err != nil {
		return fmt.Errorf("删忘掉的 %d 行: %w", len(deletes), err)
	}
	m.mu.Lock()
	for _, d := range deletes {
		delete(m.removed, rowKey{d.ClusterID, d.Namespace, d.Service, d.Environment})
	}
	m.mu.Unlock()

	if err := m.repo.Upsert(ctx, storable(upserts, func(w database.TracedServiceWorkload) (string, string) { return w.ClusterID, w.Service })); err != nil {
		return fmt.Errorf("写 %d 行: %w", len(upserts), err)
	}
	m.mu.Lock()
	for i := range upserts {
		written := upserts[i]
		if e := m.entries[rowKey{written.ClusterID, written.Namespace, written.Service, written.Environment}]; e != nil {
			e.stored = &written
		}
	}
	m.mu.Unlock()

	if purge {
		// 读回失败时内存里没有、库里还有的行，也按同一条规则清
		if _, err := m.repo.DeleteConfirmedBefore(ctx, now.Add(-abandonAfter)); err != nil {
			return fmt.Errorf("清很久没确认的行: %w", err)
		}
		if _, err := m.repo.DeleteKnownEnvsSeenBefore(ctx, now.Add(-apm.ServiceWorkloadWindow)); err != nil {
			return fmt.Errorf("清 7 天没见过的服务环境: %w", err)
		}
		m.mu.Lock()
		m.purgedAt = now
		m.mu.Unlock()
	}
	return nil
}

// nameShown 提醒里写名字开头的多少个字节
const nameShown = 40

// storable 去掉服务名太长、存不进库的那几条，各留一条提醒：一条存不进，同一批都会退回。
// 去掉的照样当作写过（隔 persistStep 才再提醒一次）；内存里一直认得，只是重启之后要重新认
func storable[T any](rows []T, nameOf func(T) (clusterID, service string)) []T {
	kept := make([]T, 0, len(rows))
	for _, row := range rows {
		clusterID, service := nameOf(row)
		if len(service) <= apm.MaxServiceNameLen {
			kept = append(kept, row)
			continue
		}
		log.Warn("服务名太长，它与工作负载的对应不存进库，重启之后要重新认", "clusterID", clusterID,
			"length", len(service), "limit", apm.MaxServiceNameLen, "startsWith", strings.ToValidUTF8(service[:nameShown], ""))
	}
	return kept
}
