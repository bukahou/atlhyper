package memoryfill

import (
	"cmp"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// near_limit.go 一直贴着上限的容器。在涨、一天之内会到上限的由 judge.go 说；已经停在上限跟前、涨不出多少的它不说，这里说

const (
	// NearLimitPercent 十分钟里最低也用到上限的百分之几，算贴着。用最低的：垃圾回收的锯齿顶到上限又落回来的不算。
	// 文件缓存一般顶不到这里：working set 不算可以随时丢掉的文件缓存。内核用多代回收（MGLRU）时，读过的文件几乎都不算在内；
	// 老的回收办法会把常用的一部分留在里面，上限十几 GiB 以上的可能因此到 95%
	NearLimitPercent = 95
	// nearLimitLeaves 已经贴着的，落到上限的百分之几以下才算离开：在 95% 上下抖的不来回变
	nearLimitLeaves = 90
	// NearLimitAfter 贴着多久才说：一两个小时的批处理、启动时装数据都会过去
	NearLimitAfter = 3 * time.Hour
	// nearGap 断了这么多格以上的不当成一直，从头算
	nearGap = 6

	nearRise = 0.01 // 涨了上限的这么多才算在涨
	hour     = int64(time.Hour / Cell)
)

// noteNear 满了一格：从哪一格起一直贴着上限。until 是正在记的那一格
func (s *series) noteNear(until int64) {
	i := until - s.First - 1
	for i >= 0 && s.Low[i] == 0 {
		i--
	}
	if i < 0 {
		return
	}
	cell, low := s.First+i, float64(s.Low[i])/fullScale*100
	switch {
	case until-cell > nearGap:
		s.NearFrom = 0
	case s.NearFrom == 0 && low >= NearLimitPercent:
		s.NearFrom = cell
		if i == 0 {
			s.NearBefore = cellTime(cell).Sub(s.Started) > startupSkip // 起来很久才开始看的
		} else {
			s.NearBefore = s.Low[i-1] == 0 // 刚断过一阵
		}
	case s.NearFrom != 0 && low < nearLimitLeaves:
		s.NearFrom = 0
	}
}

// nearLimit 这一刻是不是一直贴着上限；断着、不够久的为 false
func (s *series) nearLimit(now time.Time) (aiops.MemoryNearLimit, bool) {
	last := len(s.High) - 2 // 最后一格正在记
	for last >= 0 && s.High[last] == 0 {
		last--
	}
	if s.NearFrom == 0 || last < 0 || cellOf(now)-s.First-int64(last) > nearGap || now.Sub(cellTime(s.NearFrom)) < NearLimitAfter {
		return aiops.MemoryNearLimit{}, false
	}
	used := min(float64(s.High[last])/fullScale, 1)
	near := aiops.MemoryNearLimit{Pod: s.Pod, Container: s.Container, Pods: 1, LimitBytes: s.Limit, NowBytes: int64(used * float64(s.Limit)),
		UsedPct: math.Round(used*1000) / 10, Since: cellTime(s.NearFrom), AtLeast: s.NearBefore}
	near.LeftBytes = s.Limit - near.NowBytes
	from := int(max(s.NearFrom-s.First, 0))
	near.Rising = s.hourAverage(last-int(hour)+1, last)-s.hourAverage(from, from+int(hour)-1) >= nearRise
	return near, true
}

// hourAverage 这几格里最低的数的平均（占上限的比例）
func (s *series) hourAverage(from, to int) float64 {
	sum, count := 0.0, 0
	for i := max(from, 0); i <= min(to, len(s.Low)-1); i++ {
		if s.Low[i] > 0 {
			sum, count = sum+float64(s.Low[i])/fullScale, count+1
		}
	}
	return sum / float64(max(count, 1))
}

// NearLimit 一直贴着上限的各容器，最要紧的在前：还在涨的，再是离上限近的、时间长的
func (t *Tracker) NearLimit(clusterID string, now time.Time) []aiops.MemoryNearLimit {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil {
		return nil
	}
	merged := map[string]aiops.MemoryNearLimit{}
	for _, s := range c.series {
		near, ok := s.nearLimit(now)
		if !ok || s.subject == "" {
			continue
		}
		near.Namespace, near.Type, near.Name = aiops.SplitEntityKey(s.subject)
		key := s.subject + "\x00" + s.Container
		if before, seen := merged[key]; seen {
			near.Pods = before.Pods + 1
			if urgentFirst(before, near) < 0 {
				before.Pods = near.Pods
				near = before
			}
		}
		merged[key] = near
	}
	out := make([]aiops.MemoryNearLimit, 0, len(merged))
	for _, near := range merged {
		out = append(out, near)
	}
	slices.SortFunc(out, urgentFirst)
	return out
}

func urgentFirst(a, b aiops.MemoryNearLimit) int {
	if a.Rising != b.Rising {
		if a.Rising {
			return -1
		}
		return 1
	}
	return cmp.Or(cmp.Compare(b.UsedPct, a.UsedPct), a.Since.Compare(b.Since), cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name),
		cmp.Compare(a.Container, b.Container), cmp.Compare(a.Pod, b.Pod))
}
