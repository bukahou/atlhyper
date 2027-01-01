package source

import "AtlHyper/atlhyper_master/notify/notifier/alert"

// 来源只入队、不等待（在快照处理的主路径上，等不起）：队列满或管道已停止时这一条不会补发，
// 每一条都在来源这一侧留一条 WARN，写明是哪个来源、哪种变化、哪个对象；⛔ 不写告警正文（事件消息里可能有业务内容）

// submitAlert 提交一条告警；没入队时留痕
func submitAlert(s AlertSubmitter, a alert.Alert) {
	if s.Submit(a) {
		return
	}
	log.Warn("通知队列已满或管道已停止，这条告警没有入队，不会补发",
		"source", string(a.Source), "status", string(a.Status), "fingerprint", a.Fingerprint, "cluster", a.ClusterID)
}
