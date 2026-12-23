package cluster

// ClusterSummary 集群摘要统计
type ClusterSummary struct {
	TotalNodes         int `json:"totalNodes"`
	ReadyNodes         int `json:"readyNodes"`
	TotalPods          int `json:"totalPods"`
	RunningPods        int `json:"runningPods"`
	PendingPods        int `json:"pendingPods"`
	FailedPods         int `json:"failedPods"`
	TotalDeployments   int `json:"totalDeployments"`
	HealthyDeployments int `json:"healthyDeployments"`
	TotalStatefulSets  int `json:"totalStatefulSets"`
	TotalDaemonSets    int `json:"totalDaemonSets"`
	TotalServices      int `json:"totalServices"`
	TotalIngresses     int `json:"totalIngresses"`
	TotalNamespaces    int `json:"totalNamespaces"`
	TotalEvents        int `json:"totalEvents"`
	WarningEvents      int `json:"warningEvents"`
}

func (s *ClusterSnapshot) GenerateSummary() ClusterSummary {
	sum := ClusterSummary{
		TotalNodes: len(s.Nodes), TotalPods: len(s.Pods),
		TotalDeployments: len(s.Deployments), TotalStatefulSets: len(s.StatefulSets),
		TotalDaemonSets: len(s.DaemonSets), TotalServices: len(s.Services),
		TotalIngresses: len(s.Ingresses), TotalNamespaces: len(s.Namespaces),
		TotalEvents: len(s.Events),
	}
	for _, n := range s.Nodes {
		if n.IsReady() {
			sum.ReadyNodes++
		}
	}
	for _, p := range s.Pods {
		switch p.Status.Phase {
		case "Running":
			sum.RunningPods++
		case "Pending":
			sum.PendingPods++
		case "Failed":
			sum.FailedPods++
		}
	}
	for _, d := range s.Deployments {
		if d.IsHealthy() {
			sum.HealthyDeployments++
		}
	}
	for _, e := range s.Events {
		if e.IsWarning() {
			sum.WarningEvents++
		}
	}
	return sum
}
