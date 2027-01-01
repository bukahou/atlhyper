package querytest

import "AtlHyper/model/cluster"

func ClusterNode(name, ip string) cluster.Node {
	return cluster.Node{
		Summary:   cluster.NodeSummary{Name: name},
		Addresses: cluster.NodeAddresses{InternalIP: ip},
	}
}
