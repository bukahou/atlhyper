package k8s

import (
	"context"
	"net/http"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/model_v3/cluster"
)

// moreStub 其余十类列表用到的查询（7 类的见 listStub）
type moreStub struct {
	listStub
	ingresses  []cluster.Ingress
	pvs        []cluster.PersistentVolume
	pvcs       []cluster.PersistentVolumeClaim
	policies   []cluster.NetworkPolicy
	quotas     []cluster.ResourceQuota
	limits     []cluster.LimitRange
	accounts   []cluster.ServiceAccount
	configmaps []cluster.ConfigMap
	namespaces []cluster.Namespace
	secrets    []cluster.Secret
	hpas       []cluster.HorizontalPodAutoscaler
	httpRoutes []cluster.HTTPRoute
	gateways   []cluster.Gateway
}

func (s moreStub) GetGateways(context.Context, string, string) ([]cluster.Gateway, bool, error) {
	return s.gateways, s.gateways == nil, nil
}

func (s moreStub) GetHPAs(context.Context, string, string) ([]cluster.HorizontalPodAutoscaler, error) {
	return s.hpas, nil
}
func (s moreStub) GetHTTPRoutes(context.Context, string, string) ([]cluster.HTTPRoute, error) {
	return s.httpRoutes, nil
}

func (s moreStub) GetIngresses(context.Context, string, string) ([]cluster.Ingress, error) {
	return s.ingresses, nil
}
func (s moreStub) GetPersistentVolumes(context.Context, string) ([]cluster.PersistentVolume, error) {
	return s.pvs, nil
}
func (s moreStub) GetPersistentVolumeClaims(context.Context, string, string) ([]cluster.PersistentVolumeClaim, error) {
	return s.pvcs, nil
}
func (s moreStub) GetNetworkPolicies(context.Context, string, string) ([]cluster.NetworkPolicy, error) {
	return s.policies, nil
}
func (s moreStub) GetResourceQuotas(context.Context, string, string) ([]cluster.ResourceQuota, error) {
	return s.quotas, nil
}
func (s moreStub) GetLimitRanges(context.Context, string, string) ([]cluster.LimitRange, error) {
	return s.limits, nil
}
func (s moreStub) GetServiceAccounts(context.Context, string, string) ([]cluster.ServiceAccount, error) {
	return s.accounts, nil
}
func (s moreStub) GetConfigMaps(context.Context, string, string) ([]cluster.ConfigMap, error) {
	return s.configmaps, nil
}
func (s moreStub) GetNamespaces(context.Context, string) ([]cluster.Namespace, error) {
	return s.namespaces, nil
}
func (s moreStub) GetSecrets(context.Context, string, string) ([]cluster.Secret, error) {
	return s.secrets, nil
}

// 其余十类列表：输入填满时响应与规格逐项一致；输入为空时 data 是空数组仍合规
func TestK8sMoreLists_MatchSpec(t *testing.T) {
	var full moreStub
	full.ingresses, full.pvs, full.pvcs = make([]cluster.Ingress, 1), make([]cluster.PersistentVolume, 1), make([]cluster.PersistentVolumeClaim, 1)
	full.policies, full.quotas, full.limits = make([]cluster.NetworkPolicy, 1), make([]cluster.ResourceQuota, 1), make([]cluster.LimitRange, 1)
	full.accounts, full.configmaps, full.namespaces, full.secrets = make([]cluster.ServiceAccount, 1), make([]cluster.ConfigMap, 1), make([]cluster.Namespace, 1), make([]cluster.Secret, 1)
	full.hpas, full.httpRoutes, full.gateways = make([]cluster.HorizontalPodAutoscaler, 1), make([]cluster.HTTPRoute, 1), make([]cluster.Gateway, 1)
	for _, p := range []any{&full.ingresses[0], &full.pvs[0], &full.pvcs[0], &full.policies[0], &full.quotas[0], &full.limits[0],
		&full.accounts[0], &full.configmaps[0], &full.namespaces[0], &full.secrets[0], &full.hpas[0], &full.httpRoutes[0], &full.gateways[0]} {
		contract.Fill(p)
	}
	cases := []struct {
		path string
		list func(moreStub) http.HandlerFunc
	}{
		{"/api/v2/ingresses", func(s moreStub) http.HandlerFunc { return NewIngressHandler(s).List }},
		{"/api/v2/pvs", func(s moreStub) http.HandlerFunc { return NewPVHandler(s).List }},
		{"/api/v2/pvcs", func(s moreStub) http.HandlerFunc { return NewPVCHandler(s).List }},
		{"/api/v2/network-policies", func(s moreStub) http.HandlerFunc { return NewNetworkPolicyHandler(s).List }},
		{"/api/v2/resource-quotas", func(s moreStub) http.HandlerFunc { return NewResourceQuotaHandler(s).List }},
		{"/api/v2/limit-ranges", func(s moreStub) http.HandlerFunc { return NewLimitRangeHandler(s).List }},
		{"/api/v2/service-accounts", func(s moreStub) http.HandlerFunc { return NewServiceAccountHandler(s).List }},
		{"/api/v2/configmaps", func(s moreStub) http.HandlerFunc { return NewConfigMapHandler(s).List }},
		{"/api/v2/namespaces", func(s moreStub) http.HandlerFunc { return NewNamespaceHandler(s).List }},
		{"/api/v2/secrets", func(s moreStub) http.HandlerFunc { return NewSecretHandler(s).List }},
		{"/api/v2/hpas", func(s moreStub) http.HandlerFunc { return NewHPAHandler(s).List }},
		{"/api/v2/httproutes", func(s moreStub) http.HandlerFunc { return NewHTTPRouteHandler(s).List }},
		{"/api/v2/gateways", func(s moreStub) http.HandlerFunc { return NewGatewayHandler(s).List }},
	}
	for _, c := range cases {
		contract.AssertResponse(t, http.MethodGet, c.path, http.StatusOK, listBody(t, c.list(full), c.path))
		contract.AssertValid(t, http.MethodGet, c.path, http.StatusOK, listBody(t, c.list(moreStub{}), c.path))
	}
}
