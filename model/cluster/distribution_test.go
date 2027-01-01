package cluster

import "testing"

func versioned(version string, roles ...string) Node {
	return Node{Summary: NodeSummary{Name: "node-1", Roles: roles}, Info: NodeInfo{KubeletVersion: version}}
}

func TestDistributionOf(t *testing.T) {
	aks := versioned("v1.31.2")
	aks.Labels = map[string]string{"kubernetes.azure.com/cluster": "MC_shop"}
	for _, c := range []struct {
		node Node
		want Distribution
	}{
		{versioned("v1.33.1+k3s1"), DistributionK3s}, {versioned("v1.32.4+rke2r1"), DistributionRKE2}, {versioned("v1.32.3+k0s"), DistributionK0s},
		{versioned("v1.31.2-eks-7f9249a"), DistributionEKS}, {versioned("v1.32.4-gke.1234000"), DistributionGKE}, {aks, DistributionAKS},
		{versioned("v1.32.0"), ""}, {versioned(""), ""}, // kubeadm 装的、没报版本的：认不出，不猜
	} {
		if got := DistributionOf(&c.node); got != c.want {
			t.Errorf("%q：%q，应当是 %q", c.node.Info.KubeletVersion, got, c.want)
		}
	}
}

func TestUsesDatastore(t *testing.T) {
	for name, c := range map[string]struct {
		nodes []Node
		want  bool
	}{
		"k3s 单机":       {[]Node{versioned("v1.33.1+k3s1", "control-plane", "master")}, true},
		"k3s 用内置 etcd": {[]Node{versioned("v1.33.1+k3s1", "control-plane", "etcd", "master"), versioned("v1.33.1+k3s1")}, false},
		"RKE2":         {[]Node{versioned("v1.32.4+rke2r1", "control-plane", "etcd")}, false},
		"普通 K8s":       {[]Node{versioned("v1.32.0", "control-plane")}, false},
		"还不知道有哪些节点":    {nil, false},
	} {
		if got := UsesDatastore(c.nodes); got != c.want {
			t.Errorf("%s：%v", name, got)
		}
	}
}
