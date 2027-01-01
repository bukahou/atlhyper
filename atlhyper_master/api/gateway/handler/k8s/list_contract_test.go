package k8s

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 只实现 7 类列表用到的查询，其余方法不会被调用
type listStub struct {
	service.Query
	deployments  []cluster.Deployment
	statefulsets []cluster.StatefulSet
	daemonsets   []cluster.DaemonSet
	jobs         []cluster.Job
	cronjobs     []cluster.CronJob
	pods         []cluster.Pod
	services     []cluster.Service
}

func (s listStub) GetDeployments(context.Context, string, string) ([]cluster.Deployment, error) {
	return s.deployments, nil
}
func (s listStub) GetStatefulSets(context.Context, string, string) ([]cluster.StatefulSet, error) {
	return s.statefulsets, nil
}
func (s listStub) GetDaemonSets(context.Context, string, string) ([]cluster.DaemonSet, error) {
	return s.daemonsets, nil
}
func (s listStub) GetJobs(context.Context, string, string) ([]cluster.Job, error) { return s.jobs, nil }
func (s listStub) GetCronJobs(context.Context, string, string) ([]cluster.CronJob, error) {
	return s.cronjobs, nil
}
func (s listStub) GetPods(context.Context, string, model.PodQueryOpts) ([]cluster.Pod, error) {
	return s.pods, nil
}
func (s listStub) GetServices(context.Context, string, string) ([]cluster.Service, error) {
	return s.services, nil
}
func (s listStub) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{}, nil
}
func (s listStub) LatestChangeAt(context.Context, string, string) (map[string]time.Time, error) {
	return map[string]time.Time{}, nil
}

func listBody(t *testing.T, h http.HandlerFunc, path string) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, path+"?cluster_id=c1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s：%d %s", path, rec.Code, rec.Body)
	}
	return rec.Body.Bytes()
}

// 7 类资源清单的列表：输入填满时响应与规格逐项一致；输入为空时 data 是空数组仍合规
func TestK8sLists_MatchSpec(t *testing.T) {
	var full listStub
	full.deployments = make([]cluster.Deployment, 1)
	full.statefulsets = make([]cluster.StatefulSet, 1)
	full.daemonsets = make([]cluster.DaemonSet, 1)
	full.jobs = make([]cluster.Job, 1)
	full.cronjobs = make([]cluster.CronJob, 1)
	full.pods = make([]cluster.Pod, 1)
	full.services = make([]cluster.Service, 1)
	contract.Fill(&full.deployments[0])
	contract.Fill(&full.statefulsets[0])
	contract.Fill(&full.daemonsets[0])
	contract.Fill(&full.jobs[0])
	contract.Fill(&full.cronjobs[0])
	contract.Fill(&full.pods[0])
	contract.Fill(&full.services[0])
	// Pod 的 statusReason 要有容器故障才出现
	full.pods[0].Containers[0].State, full.pods[0].Containers[0].StateReason = "waiting", "CrashLoopBackOff"
	// CronJob 的「上一次」要有它创建的 Job 才出现
	full.jobs[0].OwnerKind, full.jobs[0].OwnerName, full.jobs[0].Namespace = "CronJob", full.cronjobs[0].Name, full.cronjobs[0].Namespace

	cases := []struct {
		path string
		list func(listStub) http.HandlerFunc
	}{
		{"/api/v2/deployments", func(s listStub) http.HandlerFunc { return NewDeploymentHandler(s).List }},
		{"/api/v2/statefulsets", func(s listStub) http.HandlerFunc { return NewStatefulSetHandler(s).List }},
		{"/api/v2/daemonsets", func(s listStub) http.HandlerFunc { return NewDaemonSetHandler(s).List }},
		{"/api/v2/jobs", func(s listStub) http.HandlerFunc { return NewJobHandler(s).List }},
		{"/api/v2/cronjobs", func(s listStub) http.HandlerFunc { return NewCronJobHandler(s).List }},
		{"/api/v2/pods", func(s listStub) http.HandlerFunc { return NewPodHandler(s).List }},
		{"/api/v2/services", func(s listStub) http.HandlerFunc { return NewServiceHandler(s).List }},
	}
	for _, c := range cases {
		contract.AssertResponse(t, http.MethodGet, c.path, http.StatusOK, listBody(t, c.list(full), c.path))
		contract.AssertValid(t, http.MethodGet, c.path, http.StatusOK, listBody(t, c.list(listStub{}), c.path))
	}
}

// 清单里不正常的在前（排的规则在 convert.TroubledFirst，这里看的是接口真的排了）
func TestK8sLists_TroubledFirst(t *testing.T) {
	deployment := func(name string, ready int32) cluster.Deployment {
		return cluster.Deployment{Summary: cluster.DeploymentSummary{Name: name, Namespace: "shop", Replicas: 2, Ready: ready, Available: ready, Updated: 2}}
	}
	svc := listStub{deployments: []cluster.Deployment{deployment("fine", 2), deployment("bad", 0)}}
	var body struct {
		Data []model.DeploymentItem `json:"data"`
	}
	if err := json.Unmarshal(listBody(t, NewDeploymentHandler(svc).List, "/api/v2/deployments"), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 2 || body.Data[0].Name != "bad" {
		t.Errorf("不正常的没有排在前面：%+v", body.Data)
	}
}
