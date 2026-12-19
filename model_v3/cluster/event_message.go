package cluster

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// K8s 事件消息里每次都会变、不影响「是哪一类事」的部分，按顺序换成占位。
// 3 位及以下的数（状态码、「0/3 nodes」这类计数）不换：它们区分的是不同的事
var eventMessageVariable = []struct {
	pattern *regexp.Regexp
	repl    string
}{
	{regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`), "<uuid>"},
	{regexp.MustCompile(`\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:?\d{2})?`), "<time>"},
	{regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}(:\d+)?\b`), "<ip>"},
	{regexp.MustCompile(`\b[0-9a-f]{12,}\b`), "<hex>"},
	// 控制器生成的名字后缀（ReplicaSet 的模板哈希、Pod / Job 的随机后缀），取自 K8s 生成名字用的字母表（不含元音与 0、1、3）
	{regexp.MustCompile(`-[bcdfghjklmnpqrstvwxz2456789]{5,10}\b`), "-<id>"},
	{regexp.MustCompile(`\d{4,}`), "<n>"},
}

// eventCombinedPrefix K8s 把短时间里大量相似事件并成一条时加在消息前的固定前缀（client-go 的事件聚合）
const eventCombinedPrefix = "(combined from similar events): "

// EventMessageClass K8s 事件消息的类别：去掉会变的部分（编号、哈希、时间、地址、生成的名字后缀、4 位以上的数）后取摘要。
// 同一对象同一原因的几条事件按它分开：拉取被限流与之后的 ImagePullBackOff 是两类，同一条消息反复出现仍是一类。
// 类别是落库去重、事件证据合并的键。K8s 改了消息格式时类别会悄悄变、不报错：新出现的可变部分没被换掉 ⇒
// 同一件事拆成多类（去重合并不了、条数分散）；固定的部分被换掉 ⇒ 不同的事并成一类。event_message_test 用常见消息形状守着
func EventMessageClass(message string) string {
	normalized := strings.TrimPrefix(strings.TrimSpace(message), eventCombinedPrefix)
	for _, v := range eventMessageVariable {
		normalized = v.pattern.ReplaceAllString(normalized, v.repl)
	}
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:16])
}
