package query

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"AtlHyper/atlhyper_master/services/serviceidentity"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

type incidentsEngine struct {
	aiops.Engine
	list []*aiops.Incident
	err  error
}

func (e incidentsEngine) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return e.list, len(e.list), e.err
}

type fixedColors map[serviceidentity.ColorKey]int

func (c fixedColors) Of(string) map[serviceidentity.ColorKey]int { return c }

func directorySnap() *cluster.ClusterSnapshot {
	svc := func(ns, name, env string) apm.APMService {
		return apm.APMService{Namespace: ns, K8sNamespace: ns, Name: name, Environment: env}
	}
	return &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
		svc("shop", "shop-api", "production"), svc("shop", "shop-cart", "production"), svc("shop-dev", "shop-api-dev", "dev"),
		svc("bots", "bots-server", ""), svc("lab", "lab-api", "staging"),
		svc("twin", "twin-api", "production"), svc("twin", "twin-api", "dev"),
	}}}
}

// 每起事件算在它那个环境的按钮上：服务按键里的环境，别的 K8s 对象按同一个命名空间里的服务，节点不分环境
func TestServiceDirectory_OpenIncidentsPerEnvironment(t *testing.T) {
	incidents := []*aiops.Incident{
		{ID: "prod", RootCause: aiops.ServiceKey("shop", "shop-api", "production")},
		{ID: "dev", RootCause: aiops.ServiceKey("shop-dev", "shop-api-dev", "dev")},
		{ID: "twin", RootCause: aiops.ServiceKey("twin", "twin-api", "dev")}, // 名字、命名空间都一样，只有环境不同
		{ID: "unlabeled", RootCause: aiops.ServiceKey("bots", "bots-server", "")},
		{ID: "by-name", RootCause: aiops.ServiceKey("lab", "lab-api", "")},
		{ID: "workload", RootCause: aiops.EntityKey("lab", "pod", "lab-api-0"), Subject: aiops.EntityKey("lab", "deployment", "lab-api")},
		{ID: "no-service", RootCause: aiops.EntityKey("blog-dev", "pod", "blog-0"), Subject: aiops.EntityKey("blog-dev", "deployment", "blog")},
		{ID: "node", RootCause: aiops.EntityKey(aiops.ClusterScope, "node", "node-1"), Subject: aiops.EntityKey(aiops.ClusterScope, "node", "node-1")},
	}
	q := NewServicesQuery(&snapStore{snap: directorySnap()}, incidentsEngine{list: incidents})
	q.colors = fixedColors{{App: "shop", Service: "shop-api"}: 5}
	groups, err := q.IncidentEnvGroups(context.Background(), "c1", incidents)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"prod": "production", "dev": "dev", "twin": "dev", "unlabeled": "production", "by-name": "staging", "workload": "staging", "no-service": "dev"}
	if fmt.Sprint(groups) != fmt.Sprint(want) {
		t.Errorf("事件的环境 %v\nwant %v", groups, want)
	}
	out, err := q.GetServiceDirectory(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, e := range out.Environments {
		got += fmt.Sprintf("%s:%d ", e.Group, e.OpenIncidents)
	}
	if got != "production:2 dev:3 staging:2 " {
		t.Errorf("每组环境没好的事件 %s", got)
	}
	for _, v := range out.Services {
		if want := map[string]int{"shop-api": 5, "shop-api-dev": 5}[v.Name]; v.Color != want {
			t.Errorf("%s 是第 %d 种颜色，want %d", v.Name, v.Color, want)
		}
	}
}

// 事件没读到不能当成都没有事件
func TestServiceDirectory_IncidentsUnread(t *testing.T) {
	q := NewServicesQuery(&snapStore{snap: directorySnap()}, incidentsEngine{err: errors.New("库读不了")})
	if out, err := q.GetServiceDirectory(context.Background(), "c1"); err == nil {
		t.Errorf("want 出错，得到 %+v", out)
	}
}

func TestServiceDirectory_NoSnapshot(t *testing.T) {
	q := NewServicesQuery(&snapStore{}, nil)
	if out, err := q.GetServiceDirectory(context.Background(), "c1"); out != nil || err != nil {
		t.Errorf("%+v %v，want 都为空", out, err)
	}
}
