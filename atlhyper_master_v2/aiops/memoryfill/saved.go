package memoryfill

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/common"
)

const (
	// saveEvery 多久落一次库；有新开的、结束的不等
	saveEvery = 30 * time.Minute
	// 落库的只有可能在涨的那些：用到上限的三成以上、已经涨了上限的 3%；与一直贴着上限的（要知道贴了多久）。
	// 别的平着的重启之后从头记也不耽误
	savedLevel, savedRise = 0.3, 0.03
	maxSaved              = 256 << 20 // 解压之后最多读这么多
)

// saved 一个集群落库的样子（JSON 再压缩）
type saved struct {
	Levels map[string]level
	Series map[string]series
	Rising map[string]rising
	Ends   map[string]aiops.MemoryEnd
	Said   map[string]said
}

// Snapshot 该落库的集群各一份；all = 不管到没到点（停机时）
func (t *Tracker) Snapshot(now time.Time, all bool) (map[string][]byte, error) {
	t.mu.Lock()
	due := map[string]saved{}
	for id, c := range t.clusters {
		if c.round == 0 || !(all || c.changed || now.Sub(c.savedAt) >= saveEvery) {
			continue
		}
		due[id] = c.copyOut()
		c.changed, c.savedAt = false, now
	}
	t.mu.Unlock()
	out := make(map[string][]byte, len(due))
	for id, s := range due {
		raw, err := json.Marshal(s)
		if err != nil {
			return nil, fmt.Errorf("内存走势写成 JSON: %w", err)
		}
		if out[id], err = common.GzipBytes(raw); err != nil {
			return nil, fmt.Errorf("压缩内存走势: %w", err)
		}
	}
	return out, nil
}

func (c *clusterMemory) copyOut() saved {
	s := saved{Levels: make(map[string]level, len(c.levels)), Series: map[string]series{}, Rising: make(map[string]rising, len(c.rising)), Ends: maps.Clone(c.ends), Said: make(map[string]said, len(c.said))}
	for owner, last := range c.said {
		s.Said[owner] = *last
	}
	for key, l := range c.levels {
		s.Levels[key] = *l
	}
	for key, r := range c.rising {
		s.Rising[key] = *r
	}
	for key, one := range c.series {
		if r := c.rising[key]; r == nil && one.NearFrom == 0 && !one.climbing() {
			continue
		}
		kept := *one
		kept.Low, kept.High = slices.Clone(one.Low), slices.Clone(one.High)
		s.Series[key] = kept
	}
	return s
}

func (s *series) climbing() bool {
	var first, last uint16
	for _, v := range s.Low {
		if v == 0 {
			continue
		}
		if first == 0 || v < first {
			first = v
		}
		last = v
	}
	return last > savedLevel*fullScale && float64(last)-float64(first) > savedRise*fullScale
}

// Restore 主控启动时放回去
func (t *Tracker) Restore(clusterID string, data []byte) error {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("解压内存走势: %w", err)
	}
	var s saved
	if err := json.NewDecoder(io.LimitReader(zr, maxSaved)).Decode(&s); err != nil {
		return fmt.Errorf("读内存走势: %w", err)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.of(clusterID)
	for key, l := range s.Levels {
		c.levels[key] = &l
	}
	for key, one := range s.Series {
		c.series[key] = &one
	}
	for key, r := range s.Rising {
		c.rising[key] = &r
	}
	maps.Copy(c.ends, s.Ends)
	for owner, last := range s.Said {
		c.said[owner] = &last
	}
	return nil
}
