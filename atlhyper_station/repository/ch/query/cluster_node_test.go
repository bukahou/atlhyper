package query

import "AtlHyper/model/cluster"

func clusterNode(name, ip string) cluster.Node {
	return cluster.Node{
		Summary:   cluster.NodeSummary{Name: name},
		Addresses: cluster.NodeAddresses{InternalIP: ip},
	}
}
