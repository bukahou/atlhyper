package query

import "AtlHyper/model_v3/cluster"

// podPhases 各种状态的 Pod 有几个
type podPhases struct {
	total, running, pending, failed, succeeded, unknown int
}

func countPodPhases(pods []cluster.Pod) podPhases {
	c := podPhases{total: len(pods)}
	for _, p := range pods {
		switch p.Status.Phase {
		case "Running":
			c.running++
		case "Pending":
			c.pending++
		case "Failed":
			c.failed++
		case "Succeeded":
			c.succeeded++
		default:
			c.unknown++
		}
	}
	return c
}

// readyPercent 该跑着的里面有多少在跑。正常跑完的任务（Succeeded）本来就不该再跑，不进分母：
// 算进去的话，定时任务留着的历史越多，集群看起来越不健康。没有 Pod 时为 0
func (c podPhases) readyPercent() float64 {
	expected := c.total - c.succeeded
	switch {
	case c.total == 0:
		return 0
	case expected == 0:
		return 100
	}
	return float64(c.running) / float64(expected) * 100
}
