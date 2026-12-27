// Package memoryfill 容器内存照现在的样子涨下去，一天之内会不会到上限。
//
// 只看快照里已有的用量（metrics-server 的 working set：用着的内存去掉可以随时丢掉的文件缓存，比系统终止容器时看的略小）。
// 十分钟记一格，记这一次启动以来最近一天的最低与最高；每满一格判一次。怎么判见 judge.go，出了结论之后怎么收见 tracker.go
package memoryfill

import (
	"math"
	"time"
)

const (
	// Cell 多久记一格
	Cell = 10 * time.Minute
	// keepCells 留多少格：看一整天要 145 格，多出来的给断过的几格
	keepCells = 150
	// startupSkip 刚启动的这一段不看：装数据、预热都在这时候
	startupSkip = 30 * time.Minute
	// fullScale 格子里的数是占上限的几分之几（0 = 这一格没有数）
	fullScale = 60000
)

func cellOf(at time.Time) int64 { return at.Unix() / int64(Cell/time.Second) }

func cellTime(cell int64) time.Time { return time.Unix(cell*int64(Cell/time.Second), 0).UTC() }

// series 一个容器这一次启动以来的内存。low / high 从 first 那一格起，一格一个最低与最高
type series struct {
	Pod, Container string
	Restarts       int32
	Limit          int64     // 上限（字节）
	Started        time.Time // 这一次什么时候起来的
	First          int64
	Low, High      []uint16
	// NearFrom 从哪一格起一直贴着上限（near_limit.go；0 = 没有）；NearBefore 那是开始看它的时刻，之前就可能已经这样
	NearFrom   int64 `json:",omitempty"`
	NearBefore bool  `json:",omitempty"`

	subject   string // 归到哪个工作负载
	limitText string // 上限的原文：没变就不重新解析
	seen      int64  // 最近一次出现在哪一轮
	busy      bool   // 正在记的一格里已经有数
}

func (s *series) lastCell() int64 { return s.First + int64(len(s.Low)) - 1 }

// add 记一个数；开始了新的一格时 full = true（上一格满了，可以判了）
func (s *series) add(cell, bytes int64) (full bool) {
	v := uint16(min(max(math.Round(float64(bytes)/float64(s.Limit)*fullScale), 1), math.MaxUint16))
	if len(s.Low) == 0 {
		s.First = cell
	}
	for next := s.First + int64(len(s.Low)); next <= cell; next++ {
		s.Low, s.High, full = append(s.Low, 0), append(s.High, 0), s.busy
	}
	if extra := len(s.Low) - keepCells; extra > 0 {
		s.Low, s.High, s.First = append(s.Low[:0], s.Low[extra:]...), append(s.High[:0], s.High[extra:]...), s.First+int64(extra)
	}
	i := cell - s.First
	if i < 0 {
		return false // 时钟往回走了
	}
	if s.Low[i] == 0 || v < s.Low[i] {
		s.Low[i] = v
	}
	s.High[i], s.busy = max(s.High[i], v), true
	if full {
		s.noteNear(cell)
	}
	return full
}

// curve 判断用的一段：已经满了的各格，去掉刚启动的那一段。数都是占上限的比例
type curve struct {
	from  int64     // 第一格
	low   []float64 // 没有数的为 -1
	floor []float64 // 从这一格往后再没低于过的数：垃圾回收的锯齿、一天里的起落都会把它压平
	high  []float64
	have  []int // 到这一格为止有数的格数
}

// curveOf until 是正在记的那一格（不算在内）；一格都没有时 ok = false
func (s *series) curveOf(until int64) (c curve, ok bool) {
	from := max(s.First, cellOf(s.Started.Add(startupSkip+Cell-time.Second)))
	n := int(min(until, s.First+int64(len(s.Low))) - from)
	if n <= 0 || s.Low[from-s.First+int64(n)-1] == 0 {
		return curve{}, false // 刚满的那一格没有数：断着，等有了再判
	}
	c = curve{from: from, low: make([]float64, n), high: make([]float64, n), floor: make([]float64, n), have: make([]int, n)}
	lowest, count := math.Inf(1), 0
	for i := range n {
		at := int(from-s.First) + i
		c.low[i], c.high[i] = float64(s.Low[at])/fullScale, float64(s.High[at])/fullScale
		if s.Low[at] == 0 {
			c.low[i] = -1
		} else {
			count++
		}
		c.have[i] = count
	}
	for i := n - 1; i >= 0; i-- {
		if c.low[i] >= 0 {
			lowest = min(lowest, c.low[i])
		}
		c.floor[i] = lowest
	}
	return c, true
}

func (c curve) now() float64 { return c.floor[len(c.floor)-1] }

// covered 最后 cells 格里有数的够不够（断过一阵的不判）
func (c curve) covered(cells int) bool {
	n := len(c.low)
	if n < cells+1 {
		return false
	}
	have := c.have[n-1]
	if before := n - cells - 2; before >= 0 {
		have -= c.have[before]
	}
	return float64(have) >= 0.8*float64(cells+1)
}

// swing 最近一小时里一格之内的起伏（小锯齿的高度）：先到上限的是尖，不是底
func (c curve) swing() float64 {
	sum, count := 0.0, 0
	for i := max(len(c.low)-6, 0); i < len(c.low); i++ {
		if c.low[i] >= 0 {
			sum, count = sum+c.high[i]-c.low[i], count+1
		}
	}
	return sum / float64(max(count, 1))
}
