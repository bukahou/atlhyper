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
		got := ReposForService(c.rows, c.snap, "app-dev", c.service, c.workload)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s：%v，want %v", c.name, got, c.want)
		}
	}
}
