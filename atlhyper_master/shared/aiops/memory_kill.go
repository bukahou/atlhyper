package aiops

import (
	"time"

	"AtlHyper/atlhyper_master/shared/wording"
)

// ReasonOOMKilled 容器内存到了上限（或节点内存不够）被系统终止，K8s 的叫法
const ReasonOOMKilled = "OOMKilled"

// MemoryKill 一个容器内存撑满被终止的那一次：通知按它写
type MemoryKill struct {
	Pod, Container string
	// Limit 内存上限（K8s 的写法，如 512Mi）；没设上限为空：那是节点的内存不够
	Limit string
	At    time.Time
	// Back 被终止的都已经自己起来、在接请求；Pods 这个工作负载一共几个 Pod 被终止
	Back bool
	Pods int
	// Restarts 这个容器一共重启过几次（K8s 数的）；不知道为 0
	Restarts int `json:",omitempty"`
	// First 这个工作负载 24 小时里的第一次：还没升级也告诉人一次；之后的按「反复出现」的规矩
	First bool
	// Told 这一起里已经告诉过、之后没有新的事：别的副本也被终止了一次，都已经起来。不再发，恢复时也不发；
	// 同一个容器又被终止、或没起来的不算
	Told bool
	// Looping 现在的样子是反复重启、没就绪，它最近一次是这样被终止的：只说明为什么，不算又一次新的事
	Looping bool `json:",omitempty"`
}

// WordsIn 给人看的一句：哪个容器、上限多少、什么时候（At 是哪个时区就按哪个写）、现在怎样。
// serving 工作负载断着几个副本、还接不接得了请求；都在、不知道的为空串
func (k MemoryKill) WordsIn(c *wording.Copy, serving string) string {
	t := &c.Summary
	sentence, pods, now := t.MemoryKillAtLimit, "", t.MemoryKillBack
	if k.Limit == "" {
		sentence = t.MemoryKillNoLimit
	}
	if k.Pods > 1 {
		pods = wording.Fill(t.MemoryKillPods, "n", k.Pods)
	}
	many := k.Limit != "" && k.Restarts >= 2 // 不是头一回了：反复被终止比哪一刻被终止要紧
	switch {
	case serving != "":
		now = serving
	case !k.Back:
		now = t.MemoryKillNotBack
	case many:
		now = c.Now.MemoryRunsAgain
	}
	if many {
		return wording.Fill(c.Now.MemoryKilledMany, "limit", k.Limit, "n", k.Restarts, "now", now)
	}
	return wording.Fill(sentence, "container", k.Container, "limit", k.Limit, "at", k.At.Format(wording.ShortTime), "pods", pods, "now", now)
}
