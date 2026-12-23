package aiops

import (
	"fmt"
	"time"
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
	// First 这个工作负载 24 小时里的第一次：还没升级也告诉人一次；之后的按「反复出现」的规矩
	First bool
	// Told 这一起里已经告诉过、之后没有新的事：别的副本也被终止了一次，都已经起来。不再发，恢复时也不发；
	// 同一个容器又被终止、或没起来的不算
	Told bool
}

// Words 给人看的一句：哪个容器、上限多少、什么时候、起来了没有、先看哪里
func (k MemoryKill) Words() string {
	why := fmt.Sprintf("内存到了上限 %s", k.Limit)
	if k.Limit == "" {
		why = "没设内存上限，节点的内存不够了"
	}
	pods := ""
	if k.Pods > 1 {
		pods = fmt.Sprintf("，一共 %d 个 Pod", k.Pods)
	}
	now := "已经自己起来了"
	if !k.Back {
		now = "还没都起来"
	}
	return fmt.Sprintf("容器 %s %s，%s UTC 被系统终止%s；%s。先看它的内存曲线：一路涨上去的多半是漏，突然冲高的看那一刻在处理什么",
		k.Container, why, k.At.UTC().Format("01-02 15:04"), pods, now)
}
