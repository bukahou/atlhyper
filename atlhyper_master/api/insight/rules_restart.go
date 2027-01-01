package insight

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// RecentTerminationWindow 见 model.RecentTerminationWindow（规则只在那一处）
const RecentTerminationWindow = model.RecentTerminationWindow

// podRestart 一个 Pod 的重启：累计次数（各容器之和）与上一次重启的时刻
type podRestart struct {
	name     string
	restarts int32
	at       time.Time // 重启过的容器里上一次结束最晚的那个时刻；零值 = 时刻不知道
}

// recentRestartOf 近期重启过的 Pod（规则在 cluster.Pod.RecentRestart，事件详情的影响一栏同用）；时刻不知道的照旧算、不写时刻
func recentRestartOf(p *cluster.Pod, cutoff time.Time) (podRestart, bool) {
	at, ok := p.RecentRestart(cutoff)
	if !ok {
		return podRestart{}, false
	}
	return podRestart{name: p.Summary.Name, restarts: p.Status.Restarts, at: at}, true
}

// mostRestartedRecently 近期重启过的 Pod 里累计重启最多的（同样多取在前的）；都没有为 nil
func mostRestartedRecently(pods []cluster.Pod, cutoff time.Time) *podRestart {
	var top *podRestart
	for i := range pods {
		if pods[i].IsFinished() { // 被赶走的、跑完的早就不在跑了，替它的那个另算
			continue
		}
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
