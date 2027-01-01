package convert

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// 资源抽屉：网络与存储几类的详情

// K8sServiceDetail Service 抽屉；后面的 Pod 用 snap.SelectedBackends（Agent 没带 EndpointSlice 时按选择器推）
func K8sServiceDetail(src *cluster.Service, snap *cluster.ClusterSnapshot, now time.Time) model.K8sServiceDetail {
	svc := *src
	svc.Backends = serviceresolve.Of(snap).SelectedBackends(src)
	// 后端来自 EndpointSlice 时随 Service 那一类采；没有时 SelectedBackends 按选择器从 Pod 找
	backendsFrom := cluster.StaleKindServices
	if src.Backends == nil {
		backendsFrom = cluster.StaleKindPods
	}
	ports := make([]model.DetailServicePort, 0, len(src.Ports))
	for _, p := range src.Ports {
		ports = append(ports, model.DetailServicePort{Name: p.Name, Port: p.Port, TargetPort: p.TargetPort, Protocol: p.Protocol, NodePort: p.NodePort})
	}
	backends := []model.DetailBackend{}
	if svc.Backends != nil {
		for _, e := range svc.Backends.Endpoints {
			b := model.DetailBackend{Address: e.Address, Node: e.NodeName, Ready: e.Ready}
			if e.TargetRef != nil {
				b.Pod = e.TargetRef.Name
			}
			backends = append(backends, b)
		}
	}
	sort.SliceStable(backends, func(i, j int) bool {
		if backends[i].Ready != backends[j].Ready {
			return backends[i].Ready
		}
		return backends[i].Pod < backends[j].Pod
	})
	typ := src.Summary.Type
	if typ == "" {
		typ = src.Spec.Type
	}
	return model.K8sServiceDetail{
		Name: src.Summary.Name, Namespace: src.Summary.Namespace, Status: ServiceStatus(&svc),
		Type: typ, ClusterIP: src.Summary.ClusterIP,
		ExternalIPs:         nonNil(src.Spec.ExternalIPs),
		LoadBalancerIngress: nonNil(src.Network.LoadBalancerIngress),
		ExternalName:        firstNonEmpty(src.Summary.ExternalName, src.Spec.ExternalName),
		Ports:               ports,
		Selector:            formatSelector(src.Selector),
		SessionAffinity:     src.Spec.SessionAffinity,
		CreatedAt:           stamp(src.Summary.CreatedAt),
		Backends:            backends,
		BackendsCollection:  RelatedCollectionOf(snap, now, backendsFrom),
	}
}

// IngressDetail Ingress 抽屉；整体状态取各条规则里最差的
func IngressDetail(src *cluster.Ingress, services []cluster.Service) model.IngressDetail {
	rows := IngressItems([]cluster.Ingress{*src}, services)
	rules := make([]model.DetailIngressRule, 0, len(rows))
	worst := model.ViewStatus{Tone: model.ToneOK, Code: "ready"}
	rank := map[model.Tone]int{model.ToneOK: 0, model.ToneUnknown: 1, model.ToneWarn: 2, model.ToneCrit: 3}
	pathType := map[string]string{}
	for _, r := range src.Spec.Rules {
		for _, p := range r.Paths {
			host := r.Host
			if host == "" {
				host = "*"
			}
			pathType[host+" "+p.Path] = p.PathType
		}
	}
	for _, row := range rows {
		rules = append(rules, model.DetailIngressRule{Host: row.Host, Path: row.Path, PathType: pathType[row.Host+" "+row.Path], Service: row.ServiceName, Port: row.ServicePort, Status: row.Status})
		if rank[row.Status.Tone] > rank[worst.Tone] {
			worst = row.Status
		}
	}
	tls := make([]model.DetailIngressTLS, 0, len(src.Spec.TLS))
	for _, t := range src.Spec.TLS {
		tls = append(tls, model.DetailIngressTLS{Hosts: nonNil(t.Hosts), Secret: t.SecretName})
	}
	return model.IngressDetail{
		Name: src.Summary.Name, Namespace: src.Summary.Namespace, Status: worst,
		IngressClass: firstNonEmpty(src.Spec.IngressClassName, src.Summary.IngressClass),
		Rules:        rules, TLS: tls, LoadBalancer: nonNil(src.Status.LoadBalancer),
		CreatedAt: stamp(src.Summary.CreatedAt),
		// 证书与 SLO 入口要读快照以外的数据，由查询层填
		Certs: []model.IngressCert{}, SLOHosts: []string{},
	}
}

// NetworkPolicyDetail NetworkPolicy 抽屉：每个方向管不管、只放行哪些
func NetworkPolicyDetail(src *cluster.NetworkPolicy) model.NetworkPolicyDetail {
	manages := map[string]bool{}
	for _, t := range src.PolicyTypes {
		manages[strings.ToLower(t)] = true
	}
	// 没写 policyTypes 时 K8s 默认管入站；有出站规则时也管出站
	if len(src.PolicyTypes) == 0 {
		manages["ingress"] = true
		manages["egress"] = len(src.EgressRules) > 0
	}
	direction := func(on bool, rules []cluster.NetworkPolicyRule) string {
		switch {
		case !on:
			return "not_managed"
		case len(rules) == 0:
			return "deny_all"
		}
		return "listed"
	}
	return model.NetworkPolicyDetail{
		Name: src.Name, Namespace: src.Namespace, PodSelector: selectorFromText(src.PodSelector),
		Ingress: direction(manages["ingress"], src.IngressRules), Egress: direction(manages["egress"], src.EgressRules),
		IngressRules: policyRules(src.IngressRules), EgressRules: policyRules(src.EgressRules),
		CreatedAt: src.CreatedAt,
	}
}

func policyRules(rules []cluster.NetworkPolicyRule) []model.DetailPolicyRule {
	out := make([]model.DetailPolicyRule, 0, len(rules))
	for _, r := range rules {
		rule := model.DetailPolicyRule{Peers: []model.DetailPolicyPeer{}, Ports: []string{}}
		for _, p := range r.Peers {
			peer := model.DetailPolicyPeer{Except: nonNil(p.Except)}
			switch p.Type {
			case "podSelector":
				peer.Type, peer.Selector = "pods", selectorFromText(p.Selector)
			case "namespaceSelector":
				peer.Type, peer.Selector = "namespaces", selectorFromText(p.Selector)
			case "ipBlock":
				peer.Type, peer.CIDR = "ip_block", p.CIDR
			default:
				peer.Type = "all"
			}
			rule.Peers = append(rule.Peers, peer)
		}
		for _, p := range r.Ports {
			proto := p.Protocol
			if proto == "" {
				proto = "TCP"
			}
			port := p.Port
			if port == "" {
				port = "*"
			} else if p.EndPort != nil {
				port += "-" + strconv.Itoa(int(*p.EndPort))
			}
			rule.Ports = append(rule.Ports, port+"/"+proto)
		}
		out = append(out, rule)
	}
	return out
}

// selectorFromText Agent 交来的选择器可能是 LabelSelector 的 JSON，也可能已经是 a=b 文字；都写成 a=b,c=d（空 = 全部）
func selectorFromText(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{") {
		return s
	}
	var sel struct {
		MatchLabels      map[string]string `json:"matchLabels"`
		MatchExpressions []struct {
			Key      string   `json:"key"`
			Operator string   `json:"operator"`
			Values   []string `json:"values"`
		} `json:"matchExpressions"`
	}
	if json.Unmarshal([]byte(s), &sel) != nil {
		return s
	}
	parts := []string{}
	if t := formatSelector(sel.MatchLabels); t != "" {
		parts = append(parts, t)
	}
	for _, e := range sel.MatchExpressions {
		parts = append(parts, e.Key+" "+strings.ToLower(e.Operator)+" ("+strings.Join(e.Values, ",")+")")
	}
	return strings.Join(parts, ",")
}

// PVDetail PersistentVolume 抽屉
func PVDetail(src *cluster.PersistentVolume, snap *cluster.ClusterSnapshot, now time.Time) model.PVDetail {
	var claim *model.DetailRef
	usedBy := []model.DetailRef{}
	// 没绑定申领时没人能用它，「谁在用」只取决于 PV 自己
	usedByFrom := cluster.StaleKindPersistentVolumes
	if src.ClaimRefName != "" {
		claim = &model.DetailRef{Kind: "persistentvolumeclaim", Namespace: src.ClaimRefNS, Name: src.ClaimRefName}
		usedBy = podsUsingClaim(snap, src.ClaimRefNS, src.ClaimRefName)
		usedByFrom = cluster.StaleKindPods
	}
	return model.PVDetail{
		Name: src.Name, Status: PVStatus(src.Phase), Capacity: src.Capacity, AccessModes: nonNil(src.AccessModes),
		ReclaimPolicy: src.ReclaimPolicy, StorageClass: src.StorageClass, Source: src.VolumeSourceType,
		Claim: claim, UsedBy: usedBy, UsedByCollection: RelatedCollectionOf(snap, now, usedByFrom), CreatedAt: stamp(src.CreatedAt),
	}
}

// PVCDetail PersistentVolumeClaim 抽屉
func PVCDetail(src *cluster.PersistentVolumeClaim, snap *cluster.ClusterSnapshot, now time.Time) model.PVCDetail {
	var vol *model.DetailRef
	if src.VolumeName != "" {
		vol = &model.DetailRef{Kind: "persistentvolume", Name: src.VolumeName}
	}
	return model.PVCDetail{
		Name: src.Name, Namespace: src.Namespace, Status: PVCStatus(src.Phase),
		Requested: src.RequestedCapacity, Actual: src.ActualCapacity, StorageClass: src.StorageClass,
		AccessModes: nonNil(src.AccessModes), VolumeMode: src.VolumeMode, Volume: vol,
		UsedBy: podsUsingClaim(snap, src.Namespace, src.Name), UsedByCollection: RelatedCollectionOf(snap, now, cluster.StaleKindPods),
		CreatedAt: stamp(src.CreatedAt),
	}
}

// podsUsingClaim 挂着这个申领的 Pod（Pod 的卷来源是 PVC 且名字对得上）
func podsUsingClaim(snap *cluster.ClusterSnapshot, namespace, claim string) []model.DetailRef {
	out := []model.DetailRef{}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Namespace != namespace {
			continue
		}
		for _, v := range p.Volumes {
			if v.Type == "PVC" && v.Source == claim {
				out = append(out, model.DetailRef{Kind: "pod", Namespace: namespace, Name: p.Summary.Name})
				break
			}
		}
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}
