package codechanges

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 工作负载 media 的链路名是 media-dev（采集器标了 Deployment）
func tracedSnapshot() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "media", Namespace: "app-dev"}}},
		OTel:        &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "app-dev", Service: "media-dev", Workload: "media"}}},
	}
}

// 登记的是 K8s 名、问的是链路名，或反过来：都对得上；名字相同的排在前面、去重
func TestReposForService(t *testing.T) {
	snap := tracedSnapshot()
	cases := []struct {
		name     string
		rows     []database.RepoService
		service  string
		workload string
		snap     *cluster.ClusterSnapshot
		want     []string
	}{
		{"登记 K8s 名，问链路名", []database.RepoService{{Repo: "team/media", Namespace: "app-dev", Service: "media"}}, "media-dev", "", snap, []string{"team/media"}},
		{"登记链路名，问 K8s 名", []database.RepoService{{Repo: "team/media", Namespace: "app-dev", Service: "media-dev"}}, "media", "", snap, []string{"team/media"}},
		{"名字相同", []database.RepoService{{Repo: "team/media", Namespace: "app-dev", Service: "media"}}, "media", "", snap, []string{"team/media"}},
		{"名字相同的在前、认到同一个工作负载的在后、去重", []database.RepoService{
			{Repo: "team/web", Namespace: "app-dev", Service: "media"},
			{Repo: "team/media", Namespace: "app-dev", Service: "media-dev"},
			{Repo: "team/media", Namespace: "app-dev", Service: "media-dev"},
		}, "media-dev", "", snap, []string{"team/media", "team/web"}},
		{"别的命名空间同名不算", []database.RepoService{{Repo: "team/media", Namespace: "app", Service: "media"}}, "media-dev", "", snap, nil},
		{"认不到同一个工作负载", []database.RepoService{{Repo: "team/other", Namespace: "app-dev", Service: "other"}}, "media-dev", "", snap, nil},
		{"没有快照时只按名字", []database.RepoService{{Repo: "team/media", Namespace: "app-dev", Service: "media"}}, "media-dev", "", nil, nil},
		{"按工作负载问", []database.RepoService{{Repo: "team/media", Namespace: "app-dev", Service: "media-dev"}}, "", "Deployment/media", snap, []string{"team/media"}},
	}
	for _, c := range cases {
		got := ReposForService(c.rows, c.snap, "app-dev", c.service, nil, c.workload)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s：%v，want %v", c.name, got, c.want)
		}
	}
}

// 登记带环境：不带环境的旧登记对各环境都算（阳性对照）；带环境的只对那个环境；问的一方不分环境时都算
func TestReposForService_Env(t *testing.T) {
	dev, prod, none := "dev", "prod", ""
	rows := []database.RepoService{
		{Repo: "team/all", Namespace: "shop", Service: "checkout"},
		{Repo: "team/dev-only", Namespace: "shop", Service: "checkout", Env: &dev},
		{Repo: "team/prod-only", Namespace: "shop", Service: "checkout", Env: &prod},
	}
	cases := []struct {
		name string
		env  *string
		want []string
	}{
		{"问 dev", &dev, []string{"team/all", "team/dev-only"}},
		{"问 prod", &prod, []string{"team/all", "team/prod-only"}},
		{"问没报环境的", &none, []string{"team/all"}},
		{"不分环境", nil, []string{"team/all", "team/dev-only", "team/prod-only"}},
	}
	for _, c := range cases {
		if got := ReposForService(rows, nil, "shop", "checkout", c.env, ""); !slices.Equal(got, c.want) {
			t.Errorf("%s：%v，want %v", c.name, got, c.want)
		}
	}
	// 旧登记只有不带环境的那一条：问哪个环境都找得到它（与加环境之前一样）
	if got := ReposForService(rows[:1], nil, "shop", "checkout", &dev, ""); !slices.Equal(got, []string{"team/all"}) {
		t.Errorf("旧登记问 dev：%v", got)
	}
}
