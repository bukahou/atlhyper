package wording

// NoPodsCopy 工作负载要几个副本、却一个 Pod 都没有的说法
type NoPodsCopy struct {
	None    string // {n} {why}
	Refused string
	Unknown string
}

var zhNoPods = NoPodsCopy{
	None:    "要 {n} 个副本，一个 Pod 都没有。{why}",
	Refused: "K8s 说建不出来，多半是命名空间的配额用完了，或者被准入规则拒绝；原话看事件页里的 K8s 事件",
	Unknown: "先看这个工作负载的 K8s 事件：配额用完、被准入规则拒绝、控制器停了都会这样",
}

var jaNoPods = NoPodsCopy{
	None:    "必要なレプリカは {n} 件ですが、Pod が 1 つもありません。{why}",
	Refused: "Kubernetes は Pod を作成できないと報告しています。Namespace のクォータを使い切ったか、アドミッションルールで拒否された可能性があります。原文はインシデントページの K8s イベントを確認してください",
	Unknown: "まずこのワークロードの K8s イベントを確認してください。クォータの使い切り、アドミッションルールによる拒否、コントローラーの停止などで起こります",
}

var enNoPods = NoPodsCopy{
	None:    "{n} replicas wanted, but there is not a single Pod. {why}",
	Refused: "Kubernetes reports it cannot create them, most likely because the namespace quota is used up or an admission rule rejects them; the K8s events on the incident page have the original message",
	Unknown: "Start with the K8s events of this workload: a used-up quota, an admission rule or a stopped controller all look like this",
}
