package query

import (
	"context"
	"errors"
	"testing"
	"time"

	infraquery "AtlHyper/atlhyper_master/api/query/infra"
	"AtlHyper/atlhyper_master/api/query/querytest"
	servicesquery "AtlHyper/atlhyper_master/api/query/services"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

func storeNotReady() *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{FetchedAt: time.Now(), Telemetry: cluster.TelemetryClickHouse,
		OTel:     querytest.Unread(time.Time{}, true),
		Nodes:    []cluster.Node{{Summary: cluster.NodeSummary{Name: "node-1", Ready: "True"}, Allocatable: cluster.NodeResources{CPU: "4", Memory: "8Gi", Pods: "110"}}},
		Pods:     []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-1"}, Status: cluster.PodStatus{Phase: "Running"}}},
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}}},
	}
	snap.OTel.StaleSignals = append(snap.OTel.StaleSignals, cluster.StaleKind{Kind: cluster.OTelSignalTopology, Unavailable: true})
	return snap
}

// 存储还没就绪：服务、依赖图、节点读数是没查到，不是一个都没有（空列表会让页面说「没有服务」，把有链路的说成没接链路）
func TestStoreNotReady_ListsAreNotEmpty(t *testing.T) {
	snap := storeNotReady()
	services := servicesquery.NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, nil)
	otel := infraquery.NewOTelQuery(&querytest.SnapStore{Snap: snap}, nil)
	ctx := context.Background()
	for name, read := range map[string]func() error{
		"服务列表": func() error { _, err := services.ListServiceRows(ctx, "c1", nil, apm.ServiceScope{}); return err },
		"服务详情": func() error { _, err := services.GetServiceDetail(ctx, "c1", "shop", "checkout", nil, nil); return err },
		"依赖图":  func() error { _, err := services.GetServiceMap(ctx, "c1", nil); return err },
		"节点读数": func() error { _, err := otel.ListNodeMetricsViews(ctx, "c1"); return err },
		"一台节点": func() error { _, err := otel.GetNodeDetail(ctx, "c1", "node-1"); return err },
	} {
		if err := read(); !errors.Is(err, model.ErrSnapshotNotReady) {
			t.Errorf("%s：要说还没有数据，得 %v", name, err)
		}
	}

	// 按时间窗现查到了的照常给：快照这一份还没跟上
	win := &model.APMWindow{Services: []apm.APMService{{Namespace: "shop", Name: "checkout", RPS: 1, SuccessRate: 1}}, Topology: &apm.Topology{}}
	if view, err := services.ListServiceRows(ctx, "c1", win, apm.ServiceScope{}); err != nil || len(view.Items) != 1 || len(view.Untraced) != 0 {
		t.Errorf("现查到的列表：%+v %v", view, err)
	}
	if _, err := services.GetServiceMap(ctx, "c1", win); err != nil {
		t.Errorf("现查到的依赖图：%v", err)
	}
}

// K8s 自己知道的照常：基础设施页有几台节点、几个 Pod、申请了多少；用量是不知道
func TestStoreNotReady_InfraSummaryKeepsK8s(t *testing.T) {
	sum, err := infraquery.NewOTelQuery(&querytest.SnapStore{Snap: storeNotReady()}, nil).GetInfraSummary(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if sum.TotalNodes == nil || *sum.TotalNodes != 1 || sum.Pods.Total != 1 || sum.Pods.Capacity != 110 {
		t.Errorf("K8s 的几项要照常：%+v", sum)
	}
	if sum.AvgCPUPct != nil || sum.AvgMemPct != nil || sum.DiskPct != nil {
		t.Errorf("用量是不知道，不是 0：%+v", sum)
	}
}
