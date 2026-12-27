package wording

// NodeAgentCopy 节点上的 Agent 断了时的说法
type NodeAgentCopy struct {
	Title      string // {object}：哪一台节点
	Gone, Back string // {time}：断了多久
	// WithNode 节点自己连不上了的那一条里带的一句：它的监控跟着断
	WithNode string
	// AllTitle、AllGone、AllBack 全部节点上的一起断了
	AllTitle, AllGone, AllBack string
}

var zhNodeAgent = NodeAgentCopy{
	Title:    "{object} 的监控断了",
	Gone:     "监控断了 {time}：这台的 CPU、内存、磁盘和上面的容器日志现在看不到，坏了也不会提醒。上面的应用照常，请求、链路照常看得到。先看这台上 Agent 的 Pod",
	Back:     "又收到这台的读数了，一共断了 {time}",
	WithNode: "它回来之前，这台的读数和容器日志也看不到",
	AllTitle: "各台节点的监控都断了",
	AllGone:  "断了 {time}：每一台的 CPU、内存、磁盘和容器日志现在都看不到，坏了也不会提醒。应用照常，请求、链路照常看得到。多半是 Agent 连不到 Station：先看 Agent 的 Pod 日志",
	AllBack:  "又收到各台节点的读数了，一共断了 {time}",
}

var jaNodeAgent = NodeAgentCopy{
	Title:    "{object} の監視が途絶",
	Gone:     "監視が途絶えてから {time}：このノードの CPU・メモリ・ディスクとコンテナログが見えず、悪化しても通知されません。上のアプリには影響がなく、リクエストとトレースは通常どおり見られます。まずこのノードの Agent の Pod を確認してください",
	Back:     "このノードの計測値が再び届きました（途絶えていた時間：{time}）",
	WithNode: "復帰するまで、このノードの計測値とコンテナログも見えません",
	AllTitle: "全ノードの監視が途絶",
	AllGone:  "途絶えてから {time}：全ノードの CPU・メモリ・ディスクとコンテナログが見えず、悪化しても通知されません。アプリには影響がなく、リクエストとトレースは通常どおり見られます。Agent が Station に接続できていない可能性が高いため、まず Agent の Pod のログを確認してください",
	AllBack:  "各ノードの計測値が再び届きました（途絶えていた時間：{time}）",
}

var enNodeAgent = NodeAgentCopy{
	Title:    "Monitoring lost on {object}",
	Gone:     "monitoring lost for {time}: its CPU, memory, disks and container logs can’t be seen, and you won’t be told if they get worse. Apps on it are not affected; requests and traces still show. Check the Agent Pod on this node first",
	Back:     "readings from this node are arriving again, after {time}",
	WithNode: "Until it is back, its readings and container logs can’t be seen either",
	AllTitle: "Monitoring lost on every node",
	AllGone:  "lost for {time}: CPU, memory, disks and container logs of every node can’t be seen, and you won’t be told if they get worse. Apps are not affected; requests and traces still show. Most likely the Agents can’t reach the Station: check the Agent Pods’ logs first",
	AllBack:  "readings from the nodes are arriving again, after {time}",
}
