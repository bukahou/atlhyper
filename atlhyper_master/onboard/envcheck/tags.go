package envcheck

import (
	"cmp"
	"fmt"
	"slices"

	k8sversion "k8s.io/apimachinery/pkg/util/version"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// tags 认出了什么：版本、几台机器、入口、网格、网络插件、接了几个服务、Argo CD。没读到的不写，不写成「没有」
func (c *check) tags() []model.Phrase {
	out := []model.Phrase{}
	if v := c.version(); v != "" {
		out = append(out, say(model.EnvTagVersion, "version", v, "distribution", distributionOf(c.Snapshot)))
	}
	if n := len(c.Snapshot.Nodes); n > 0 {
		out = append(out, say(model.EnvTagNodes, "count", n))
	}
	if c.env != nil {
		out = append(out, c.ingressTags()...)
		if !slices.Contains(c.env.Unread, cluster.EnvironmentAPIGroups) {
			switch kinds, unknown := meshOf(c.Snapshot); {
			case len(kinds) > 0:
				out = append(out, say(model.EnvTagMesh, "kinds", kinds))
			case unknown:
				out = append(out, say(model.EnvTagMeshUnknown))
			default:
				out = append(out, say(model.EnvTagNoMesh))
			}
			if n := networkOf(c.env); n != "" {
				out = append(out, say(model.EnvTagNetwork, "kind", n))
			}
		}
	}
	if c.reach == reachOK {
		if now, known := c.services(); max(now, known) > 0 {
			out = append(out, say(model.EnvTagApps, "count", max(now, known)))
		} else {
			out = append(out, say(model.EnvTagNoApps))
		}
	}
	if len(c.Snapshot.ArgoApps) > 0 {
		out = append(out, say(model.EnvTagArgoCD))
	}
	return out
}

func (c *check) ingressTags() []model.Phrase {
	kinds, unknown := kindsOf(entriesOf(c.Snapshot))
	var out []model.Phrase
	if len(kinds) > 0 {
		out = append(out, say(model.EnvTagIngress, "kinds", kinds))
	}
	if len(unknown) > 0 {
		out = append(out, say(model.EnvTagIngressUnknown))
	}
	if len(out) == 0 && !slices.Contains(c.env.Unread, cluster.EnvironmentIngressClasses) && !slices.Contains(c.env.Unread, cluster.EnvironmentGatewayClasses) {
		out = append(out, say(model.EnvTagNoIngress))
	}
	return out
}

// version K8s 的版本，只到次版本（1.33）：再细的对看的人没有用
func (c *check) version() string {
	full := ""
	if c.env != nil {
		full = c.env.Version
	}
	if full == "" && len(c.Snapshot.Nodes) > 0 {
		full = c.Snapshot.Nodes[0].Info.KubeletVersion
	}
	v, err := k8sversion.ParseGeneric(full)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d.%d", v.Major(), v.Minor())
}

// distributionNames 各种 K8s 的写法；不在这里的照原样
var distributionNames = map[cluster.Distribution]string{cluster.DistributionRKE2: "RKE2", cluster.DistributionEKS: "EKS", cluster.DistributionGKE: "GKE", cluster.DistributionAKS: "AKS"}

// distributionOf 是哪一种 K8s；认不出为空串
func distributionOf(snap *cluster.ClusterSnapshot) string {
	for i := range snap.Nodes {
		if d := cluster.DistributionOf(&snap.Nodes[i]); d != "" {
			return cmp.Or(distributionNames[d], string(d))
		}
	}
	return ""
}
