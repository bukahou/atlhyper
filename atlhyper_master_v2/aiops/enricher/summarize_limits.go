// atlhyper_master_v2/aiops/enricher/summarize_limits.go
// 后台分析的节流与缓存：同一事件冷却时间内不重复调模型、已完结事件的结果缓存
package enricher

import (
	"fmt"
	"time"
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
}

// ==================== Rate Limit ====================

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
			return fmt.Errorf("请等待 %d 秒后再试", int(remaining.Seconds())+1)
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

func (e *Enricher) getCache(incidentID string) *SummarizeResponse {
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
	return entry.response
}

func (e *Enricher) setCache(incidentID string, resp *SummarizeResponse) {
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
	}
}
