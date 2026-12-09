package insight

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// RecentTerminationWindow 容器上一次结束在这段时间内才算近期的事：资源抽屉里内存超限被终止标红、
// 基础设施页与节点结论点名「在重启」的 Pod 都按它。上一次结束的原因与累计重启次数会一直留在容器状态里，
// 直到下一次结束，所以要先按上一次结束的时刻核对
const RecentTerminationWindow = 24 * time.Hour

// podRestart 一个 Pod 的重启：累计次数（各容器之和）与上一次重启的时刻
type podRestart struct {
	name     string
	restarts int32
	at       time.Time // 重启过的容器里上一次结束最晚的那个时刻；零值 = 时刻不知道
}

// recentRestartOf 累计重启过、且不知道上一次重启早于 cutoff 的 Pod 才算近期重启过。
// 时刻不知道的照旧算（与内存超限标红同一处理）；有容器时刻不知道时不写时刻
func recentRestartOf(p *cluster.Pod, cutoff time.Time) (podRestart, bool) {
	if p.Status.Restarts <= 0 {
		return podRestart{}, false
	}
	r := podRestart{name: p.Summary.Name, restarts: p.Status.Restarts}
	known, unknown := false, false // 重启过的容器里有没有给出 / 没给出上一次结束时刻的
	for i := range p.Containers {
		c := &p.Containers[i]
		if c.RestartCount <= 0 {
			continue
		}
		at, ok := c.LastTerminatedAt()
		if !ok {
			unknown = true
			continue
		}
		known = true
		if at.After(r.at) {
			r.at = at
		}
	}
	switch {
	case known && !r.at.Before(cutoff):
		return r, true
	case unknown || !known: // 有容器时刻不知道（或快照里没有容器明细）：排除不了，照旧算、不写时刻
		r.at = time.Time{}
		return r, true
	}
	return podRestart{}, false
}

// mostRestartedRecently 近期重启过的 Pod 里累计重启最多的（同样多取在前的）；都没有为 nil
func mostRestartedRecently(pods []cluster.Pod, cutoff time.Time) *podRestart {
	var top *podRestart
	for i := range pods {
		if r, ok := recentRestartOf(&pods[i], cutoff); ok && (top == nil || r.restarts > top.restarts) {
			top = &r
		}
	}
	return top
}

// phrase 点名重启的那句：上一次重启的时刻知道时用 withAt 写明（UTC 的 RFC 3339），不知道时用 withoutAt 只说累计次数
func (r *podRestart) phrase(withAt, withoutAt string) model.Phrase {
	if r.at.IsZero() {
		return model.NewPhrase(withoutAt, map[string]any{"pod": r.name, "restarts": r.restarts})
	}
	return model.NewPhrase(withAt, map[string]any{"pod": r.name, "at": r.at.UTC().Format(time.RFC3339), "restarts": r.restarts})
}
