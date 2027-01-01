package convert

import (
	"reflect"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 每一类都放一个正常的在前、一个不正常的在后：排完不正常的在最前面。
// 与 AbnormalCounts 对着看：它说有正常与否之分的类，这里都要排得到（Pod 在取的时候排，K8s 事件按时间排）
func TestTroubledFirst_EveryJudgedKind(t *testing.T) {
	deployment := func(name string, ready int32) cluster.Deployment {
		return cluster.Deployment{Summary: cluster.DeploymentSummary{Name: name, Namespace: "shop", Replicas: 2, Ready: ready, Available: ready, Updated: 2}}
	}
	stateful := func(name string, ready int32) cluster.StatefulSet {
		return cluster.StatefulSet{Summary: cluster.StatefulSetSummary{Name: name, Namespace: "shop", Replicas: 2, Ready: ready, Current: 2, Updated: 2}}
	}
	daemon := func(name string, ready int32) cluster.DaemonSet {
		return cluster.DaemonSet{Summary: cluster.DaemonSetSummary{Name: name, Namespace: "shop", DesiredNumberScheduled: 2, CurrentNumberScheduled: 2, UpdatedNumberScheduled: 2, NumberReady: ready, NumberAvailable: ready}}
	}
	crit, warn := model.ViewStatus{Tone: model.ToneCrit}, model.ViewStatus{Tone: model.ToneWarn}
	failed, done := model.JobResult{Code: model.JobFailed}, model.JobResult{Code: model.JobSucceeded}
	lists := map[string]any{
		"deployment":            DeploymentItems([]cluster.Deployment{deployment("fine", 2), deployment("bad", 0)}),
		"statefulset":           StatefulSetItems([]cluster.StatefulSet{stateful("fine", 2), stateful("bad", 0)}),
		"daemonset":             DaemonSetItems([]cluster.DaemonSet{daemon("fine", 2), daemon("bad", 0)}),
		"job":                   []model.JobItem{{Name: "fine", Result: done}, {Name: "bad", Result: failed}},
		"cronjob":               []model.CronJobItem{{Name: "never"}, {Name: "fine", LastRun: &model.CronJobLastRun{Result: done}}, {Name: "bad", LastRun: &model.CronJobLastRun{Result: failed}}},
		"service":               []model.ServiceItem{{Name: "fine", Status: model.ViewStatus{Tone: model.ToneOK}}, {Name: "slow", Status: warn}, {Name: "bad", Status: crit}},
		"gateway":               []model.GatewayItem{{Name: "fine", Tone: "ok"}, {Name: "bad", Tone: "warn"}},
		"ingress":               []model.IngressItem{{Name: "fine"}, {Name: "bad", Status: warn}},
		"persistentvolume":      []model.PVItem{{Name: "fine"}, {Name: "bad", Status: crit}},
		"persistentvolumeclaim": []model.PVCItem{{Name: "fine"}, {Name: "bad", Status: warn}},
		"resourcequota":         []model.ResourceQuotaItem{{Name: "fine"}, {Name: "bad", Status: warn}},
	}
	for kind := range AbnormalCounts(&cluster.ClusterSnapshot{}) {
		list := lists[kind]
		if kind == "pod" || kind == "event" {
			continue
		}
		if list == nil {
			t.Errorf("%s 有正常与否之分，没有排", kind)
			continue
		}
		TroubledFirst(list)
		if got := reflect.ValueOf(list).Index(0).FieldByName("Name").String(); got != "bad" {
			t.Errorf("%s 排在最前面的是 %s", kind, got)
		}
	}
	services := lists["service"].([]model.ServiceItem)
	if services[1].Name != "slow" || services[2].Name != "fine" {
		t.Errorf("出错的 → 有问题的 → 其余：%+v", services)
	}
}

func TestImageText(t *testing.T) {
	for ref, want := range map[string]string{
		"registry.example.com:5000/example-org/checkout:3.5.7": "checkout:3.5.7",
		"postgres:16": "postgres:16",
		"":            "",
		"example-org/checkout@sha256:0123456789abcdef0123456789abcdef": "checkout@sha256:0123456789ab",
	} {
		if got := imageText(ref); got != want {
			t.Errorf("%s → %s，应当是 %s", ref, got, want)
		}
	}
}
