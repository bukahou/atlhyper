package podmetrics

import (
	"fmt"
	"time"

	"AtlHyper/model_v3/command"
)

// targetPoints 不指定格宽时，一条曲线大约几格
const targetPoints = 120

// steps 可选的格宽（从小到大）；最小是 kubelet 统计的采集间隔，最大是指令允许的上限
var steps = []time.Duration{
	30 * time.Second, time.Minute, 2 * time.Minute, 3 * time.Minute, 5 * time.Minute,
	10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour,
}

// Window 时间范围；Step 为 0 时按范围自动取（约 targetPoints 格）
type Window struct {
	From, To time.Time
	Step     time.Duration
}

// autoStep 能让格数不超过 targetPoints 的最小格宽（最大 1 小时）
func autoStep(window time.Duration) time.Duration {
	for _, s := range steps {
		if window/s <= targetPoints {
			return s
		}
	}
	return steps[len(steps)-1]
}

// aligned 起点往前、终点往后按格宽取整（同一段时间反复打开能用上缓存，也不丢最后一格）
func (w Window) aligned() (Window, error) {
	if !w.From.Before(w.To) {
		return w, fmt.Errorf("%w：时间范围的起点要早于终点", ErrInvalidParams)
	}
	if w.Step <= 0 {
		w.Step = autoStep(w.To.Sub(w.From))
	}
	if w.Step < command.MinPodSeriesStep*time.Second || w.Step > command.MaxPodSeriesStep*time.Second || w.Step%time.Second != 0 {
		return w, fmt.Errorf("%w：格宽须在 %d–%d 秒之间", ErrInvalidParams, command.MinPodSeriesStep, command.MaxPodSeriesStep)
	}
	from, to := w.From.UTC().Truncate(w.Step), w.To.UTC()
	if t := to.Truncate(w.Step); !t.Equal(to) {
		to = t.Add(w.Step)
	}
	return Window{From: from, To: to, Step: w.Step}, nil
}
