package resources

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

type fakeProbeStatuses struct {
	rows []model.ProbeHostStatus
	err  error
}

func (f fakeProbeStatuses) ProbeStatuses(context.Context, string) ([]model.ProbeHostStatus, error) {
	return f.rows, f.err
}

type fakeSLODomains []string

func (f fakeSLODomains) GetSLOAllDomains(context.Context, string) ([]string, error) { return f, nil }

func ingressSnap() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{Ingresses: []cluster.Ingress{{
		Summary: cluster.IngressSummary{Namespace: "shop", Name: "web"},
		Spec: cluster.IngressSpec{
			Rules: []cluster.IngressRule{{Host: "shop.example.com"}, {Host: "admin.example.com"}, {Host: ""}},
			TLS:   []cluster.IngressTLS{{Hosts: []string{"shop.example.com", "admin.example.com"}, SecretName: "web-tls"}, {Hosts: []string{"*.example.com", "shop.example.com", "docs.example.com"}}},
		},
	}}}
}

// Ingress 抽屉：TLS 里每个域名的证书（从外面探测到的）；规则与 TLS 里在 SLO 页有入口的域名
func TestIngressDetail_CertsAndSLO(t *testing.T) {
	q := NewResourceDetailQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": ingressSnap()}}, nil)
	q.Probes = fakeProbeStatuses{rows: []model.ProbeHostStatus{
		{Host: "shop.example.com", Known: true, CertKnown: true, CertDaysLeft: 80, CertNotAfter: "2027-02-23T09:10:05Z"},
		{Host: "admin.example.com", Known: true, CertKnown: true, CertDaysLeft: 5, CertNotAfter: "2026-12-10T00:00:00Z", CertExpiring: true},
		{Host: "docs.example.com", Known: true},
	}}
	q.SLODomains = fakeSLODomains{"shop.example.com", "other.example.com"}
	d, err := q.GetIngressDetail(context.Background(), "c1", "shop", "web")
	if err != nil || d == nil {
		t.Fatalf("%v %v", d, err)
	}
	days := func(n int) *int { return &n }
	want := []model.IngressCert{
		{Host: "shop.example.com", State: model.IngressCertOK, NotAfter: "2027-02-23T09:10:05Z", DaysLeft: days(80)},
		{Host: "admin.example.com", State: model.IngressCertExpiring, NotAfter: "2026-12-10T00:00:00Z", DaysLeft: days(5)},
		{Host: "docs.example.com", State: model.IngressCertNone},
	}
	if len(d.Certs) != len(want) {
		t.Fatalf("TLS 里的域名去重、去通配，按出现顺序：%+v", d.Certs)
	}
	for i := range want {
		g, w := d.Certs[i], want[i]
		if g.Host != w.Host || g.State != w.State || g.NotAfter != w.NotAfter || (g.DaysLeft == nil) != (w.DaysLeft == nil) || (g.DaysLeft != nil && *g.DaysLeft != *w.DaysLeft) {
			t.Errorf("第 %d 个：得到 %+v，期望 %+v", i, g, w)
		}
	}
	if len(d.SLOHosts) != 1 || d.SLOHosts[0] != "shop.example.com" {
		t.Errorf("在 SLO 页有入口的域名：%v", d.SLOHosts)
	}
}

// 探测结果取不到：证书一栏写「没取到」，不当成「没有证书」；抽屉照出
func TestIngressDetail_ProbeQueryFailed(t *testing.T) {
	q := NewResourceDetailQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": ingressSnap()}}, nil)
	q.Probes = fakeProbeStatuses{err: errors.New("agent timeout")}
	d, err := q.GetIngressDetail(context.Background(), "c1", "shop", "web")
	if err != nil || d == nil || len(d.Certs) != 3 {
		t.Fatalf("%+v %v", d, err)
	}
	for _, c := range d.Certs {
		if c.State != model.IngressCertQueryFailed || c.DaysLeft != nil {
			t.Errorf("%+v", c)
		}
	}
	if d.SLOHosts == nil {
		t.Error("没接 SLO 时是空数组")
	}
}
