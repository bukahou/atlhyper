package convert

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

func TestIngressItems_RowExpansion(t *testing.T) {
	src := []cluster.Ingress{
		{
			Summary: cluster.IngressSummary{
				Name:      "web-ingress",
				Namespace: "default",
				CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			},
			Spec: cluster.IngressSpec{
				Rules: []cluster.IngressRule{
					{
						Host: "example.com",
						Paths: []cluster.IngressPath{
							{
								Path:     "/api",
								PathType: "Prefix",
								Backend: &cluster.IngressBackend{
									Service: &cluster.IngressServiceBackend{
										Name:       "api-svc",
										PortNumber: 80,
									},
								},
							},
							{
								Path:     "/web",
								PathType: "Prefix",
								Backend: &cluster.IngressBackend{
									Service: &cluster.IngressServiceBackend{
										Name:     "web-svc",
										PortName: "http",
									},
								},
							},
						},
					},
					{
						Host: "admin.example.com",
						Paths: []cluster.IngressPath{
							{
								Path:     "/",
								PathType: "Prefix",
								Backend: &cluster.IngressBackend{
									Service: &cluster.IngressServiceBackend{
										Name:       "admin-svc",
										PortNumber: 8080,
									},
								},
							},
						},
					},
				},
				TLS: []cluster.IngressTLS{
					{Hosts: []string{"example.com"}},
				},
			},
		},
	}

	rows := IngressItems(src, nil)

	// 1 Ingress × (2 paths + 1 path) = 3 rows
	if len(rows) != 3 {
		t.Fatalf("len(rows) = %d, want 3", len(rows))
	}

	// Row 0: example.com /api → api-svc:80, TLS=true
	if rows[0].Host != "example.com" {
		t.Errorf("rows[0].Host = %q, want %q", rows[0].Host, "example.com")
	}
	if rows[0].Path != "/api" {
		t.Errorf("rows[0].Path = %q, want %q", rows[0].Path, "/api")
	}
	if rows[0].ServiceName != "api-svc" {
		t.Errorf("rows[0].ServiceName = %q, want %q", rows[0].ServiceName, "api-svc")
	}
	if rows[0].ServicePort != "80" {
		t.Errorf("rows[0].ServicePort = %q, want %q", rows[0].ServicePort, "80")
	}
	if !rows[0].TLS {
		t.Error("rows[0].TLS = false, want true (example.com has TLS)")
	}

	// Row 1: example.com /web → web-svc:http
	if rows[1].ServicePort != "http" {
		t.Errorf("rows[1].ServicePort = %q, want %q (port name)", rows[1].ServicePort, "http")
	}

	// Row 2: admin.example.com / → admin-svc:8080, TLS=false
	if rows[2].Host != "admin.example.com" {
		t.Errorf("rows[2].Host = %q, want %q", rows[2].Host, "admin.example.com")
	}
	if rows[2].TLS {
		t.Error("rows[2].TLS = true, want false (admin.example.com has no TLS)")
	}
}

func TestIngressItems_NoRules(t *testing.T) {
	src := []cluster.Ingress{
		{
			Summary: cluster.IngressSummary{
				Name:       "fallback",
				Namespace:  "default",
				CreatedAt:  time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
				TLSEnabled: true,
			},
			Spec: cluster.IngressSpec{
				DefaultBackend: &cluster.IngressBackend{
					Service: &cluster.IngressServiceBackend{
						Name:       "default-svc",
						PortNumber: 80,
					},
				},
			},
		},
	}

	rows := IngressItems(src, nil)
	if len(rows) != 1 {
		t.Fatalf("len(rows) = %d, want 1", len(rows))
	}
	if rows[0].Host != "*" {
		t.Errorf("Host = %q, want %q", rows[0].Host, "*")
	}
	if rows[0].ServiceName != "default-svc" {
		t.Errorf("ServiceName = %q, want %q", rows[0].ServiceName, "default-svc")
	}
}

func TestIngressItems_NilInput(t *testing.T) {
	result := IngressItems(nil, nil)
	if result == nil {
		t.Error("IngressItems(nil) should return non-nil empty slice")
	}
	if len(result) != 0 {
		t.Errorf("len = %d, want 0", len(result))
	}
}
