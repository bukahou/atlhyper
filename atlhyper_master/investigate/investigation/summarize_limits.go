// atlhyper_master_v2/aiops/enricher/summarize_limits.go
// 后台分析的节流与缓存：同一事件冷却时间内不重复调模型、已完结事件的结果缓存
package investigation

import (
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
)

// 可缓存的事件状态（已结束，数据不再变化）
var cacheableStates = map[string]bool{
	"recovery": true,
	"stable":   true,
}

// cachedResult 缓存的 AI 分析结果
type cachedResult struct {
	response *SummarizeResponse
	cachedAt time.Time
	asOf     time.Time // 按几点的情况写的
}

// ==================== Rate Limit ====================

// checkRateLimit 同一起事件在冷却时间内做完过一次后台分析（人点的或自动的）就不再调模型：*ai.CooldownError
func (e *Enricher) checkRateLimit(incidentID string) error {
	e.rateMu.Lock()
	defer e.rateMu.Unlock()

	now := time.Now()
	for id, t := range e.lastCalls {
		if now.Sub(t) > rateLimitExpiry {
			delete(e.lastCalls, id)
		}
	}

	if last, ok := e.lastCalls[incidentID]; ok {
		remaining := e.cooldown - now.Sub(last)
		if remaining > 0 {
			return &ai.CooldownError{Remaining: remaining}
		}
	}
	return nil
}

func (e *Enricher) recordCall(incidentID string) {
	e.rateMu.Lock()
	defer e.rateMu.Unlock()
	e.lastCalls[incidentID] = time.Now()
}

// ==================== 结果缓存 ====================

func (e *Enricher) getCache(incidentID string) *cachedResult {
	e.cacheMu.RLock()
	entry, ok := e.cache[incidentID]
	e.cacheMu.RUnlock()

	if !ok {
		return nil
	}
	if time.Since(entry.cachedAt) > e.cacheTTL {
		e.cacheMu.Lock()
		delete(e.cache, incidentID)
		e.cacheMu.Unlock()
		return nil
	}
	return entry
}

func (e *Enricher) setCache(incidentID string, resp *SummarizeResponse, asOf time.Time) {
	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()

	if len(e.cache) >= e.maxCache {
		var oldestID string
		var oldestTime time.Time
		for id, entry := range e.cache {
			if oldestID == "" || entry.cachedAt.Before(oldestTime) {
				oldestID = id
				oldestTime = entry.cachedAt
			}
		}
		if oldestID != "" {
			delete(e.cache, oldestID)
		}
	}

	e.cache[incidentID] = &cachedResult{
		response: resp,
		cachedAt: time.Now(),
		asOf:     asOf,
	}
}
