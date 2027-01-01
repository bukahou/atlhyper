package cluster

import "strings"

// Distribution K8s 是哪一种：从节点自己报的版本、机器的编号里认，认不出为空串
type Distribution string

const (
	DistributionK3s  Distribution = "k3s"
	DistributionRKE2 Distribution = "rke2"
	DistributionK0s  Distribution = "k0s"
	DistributionEKS  Distribution = "eks"
	DistributionGKE  Distribution = "gke"
	DistributionAKS  Distribution = "aks"
)

// distributionMarks kubelet 版本里的记号，如 v1.33.1+k3s1、v1.32.4-gke.1234000、v1.31.2-eks-7f9249a
var distributionMarks = []struct {
	mark string
	name Distribution
}{
	{"+k3s", DistributionK3s}, {"+rke2", DistributionRKE2}, {"+k0s", DistributionK0s}, {"-eks-", DistributionEKS}, {"-gke.", DistributionGKE},
}

// DistributionOf 一台节点的 K8s 是哪一种
func DistributionOf(n *Node) Distribution {
	for _, d := range distributionMarks {
		if strings.Contains(n.Info.KubeletVersion, d.mark) {
			return d.name
		}
	}
	if _, managed := n.Labels["kubernetes.azure.com/cluster"]; managed { // AKS 的 kubelet 版本里没有记号
		return DistributionAKS
	}
	return ""
}

// UsesDatastore K8s 自己的数据是不是存在 etcd 之外：k3s 单机默认用 SQLite，也能接 MySQL、PostgreSQL，API server 照样把那一项叫 etcd。
// k3s 用内置 etcd 的几台节点会带着 etcd 这个角色，那时真的是 etcd
func UsesDatastore(nodes []Node) bool {
	k3s := false
	for i := range nodes {
		for _, role := range nodes[i].Summary.Roles {
			if role == "etcd" {
				return false
			}
		}
		k3s = k3s || DistributionOf(&nodes[i]) == DistributionK3s
	}
	return k3s
}
