package snapshot

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
)

// conformanceCheckTimeout 一次自查（三条查询）的预算
const conformanceCheckTimeout = time.Minute

// ConformanceChecker 接入体检的自查：每 apm.ConformanceInterval 查一次最近 apm.ConformanceWindow，留下最近一次的结果；
// 快照组装时经 attach 带上——内容变了、或距上次带完整结果满 apm.ConformanceResend 时带完整的，其余只带查的时刻与摘要
type ConformanceChecker struct {
	repo repository.ConformanceRepository
	now  func() time.Time

	mu         sync.Mutex
	latest     *apm.ConformanceReport // 最近一次查成功的完整结果；nil = 还没查成功过
	sentDigest string                 // 上次带完整结果时的摘要
	sentFullAt time.Time              // 上次带完整结果的时刻
}

// NewConformanceChecker 创建自查；now 为 nil 用 time.Now（测试换成固定时钟）
func NewConformanceChecker(repo repository.ConformanceRepository, now func() time.Time) *ConformanceChecker {
	if now == nil {
		now = time.Now
	}
	return &ConformanceChecker{repo: repo, now: now}
}

// WithConformance 快照带上接入体检的自查结果
func WithConformance(c *ConformanceChecker) SnapshotOption {
	return func(s *snapshotService) { s.conformance = c }
}

// Run 立即查一次，之后每 interval 一次，直到 ctx 结束（Agent 启动时以 goroutine 调用）
func (c *ConformanceChecker) Run(ctx context.Context, interval time.Duration) {
	c.CheckOnce(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.CheckOnce(ctx)
		}
	}
}

// CheckOnce 查一次；失败时留着上一次的结果，记一条告警
func (c *ConformanceChecker) CheckOnce(ctx context.Context) {
	start := c.now()
	checkCtx, cancel := context.WithTimeout(ctx, conformanceCheckTimeout)
	defer cancel()
	services, err := c.repo.CheckConformance(checkCtx, start.Add(-apm.ConformanceWindow), start)
	if err != nil {
		if ctx.Err() == nil {
			log.Warn("[接入体检] 自查失败，沿用上一次的结果", "err", err)
		}
		return
	}
	if services == nil {
		services = []apm.ServiceConformance{}
	}
	report := &apm.ConformanceReport{
		CheckedAt:     c.now().UTC(),
		WindowMinutes: int(apm.ConformanceWindow / time.Minute),
		Digest:        apm.ConformanceDigest(services),
		Full:          true,
		Services:      services,
	}
	c.mu.Lock()
	c.latest = report
	c.mu.Unlock()
	log.Info("[接入体检] 自查完成", "services", len(services), "耗时ms", c.now().Sub(start).Milliseconds())
}

// attach 这一份快照带什么：还没查成功过时只带空的时刻（主控据此认出 Agent 支持体检）；
// 内容变了或距上次带完整结果满 apm.ConformanceResend 时带完整结果，否则只带时刻与摘要
func (c *ConformanceChecker) attach() *apm.ConformanceReport {
	c.mu.Lock()
	defer c.mu.Unlock()
	window := int(apm.ConformanceWindow / time.Minute)
	if c.latest == nil {
		return &apm.ConformanceReport{WindowMinutes: window}
	}
	now := c.now()
	if c.latest.Digest != c.sentDigest || now.Sub(c.sentFullAt) >= apm.ConformanceResend {
		c.sentDigest, c.sentFullAt = c.latest.Digest, now
		full := *c.latest
		return &full
	}
	return &apm.ConformanceReport{CheckedAt: c.latest.CheckedAt, WindowMinutes: window, Digest: c.latest.Digest}
}
