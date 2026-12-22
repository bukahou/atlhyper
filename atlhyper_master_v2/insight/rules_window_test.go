package insight

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/log"
)

// fakeServicesSource 记下规则交给服务三页数据源的时间窗
type fakeServicesSource struct {
	win  []*model.APMWindow
	list *model.ServiceListView
	det  *model.ServiceDetailView
	gmap *model.ServiceMapView
	envs []*string // 每次取详情时给的环境
}

func (f *fakeServicesSource) ListServiceRows(_ context.Context, _ string, win *model.APMWindow, _ *string) (*model.ServiceListView, error) {
	f.win = append(f.win, win)
	return f.list, nil
}
func (f *fakeServicesSource) GetServiceDetail(_ context.Context, _, _, _ string, win *model.APMWindow, env *string) (*model.ServiceDetailView, error) {
	f.win = append(f.win, win)
	f.envs = append(f.envs, env)
	return f.det, nil
}
func (f *fakeServicesSource) GetServiceMap(_ context.Context, _ string, win *model.APMWindow) (*model.ServiceMapView, error) {
	f.win = append(f.win, win)
	return f.gmap, nil
}

func spanOf(t *testing.T, name string, x *model.Insight, err error) any {
	t.Helper()
	if err != nil {
		t.Fatalf("%s：%v", name, err)
	}
	return x.Headline.Params["span"]
}

// 结论句说的那段时间由后端给（span，秒）：按窗口现查时是页面的时间窗，用快照时是快照覆盖的时间
func TestInsight_SpanFollowsWindow(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	week := Request{ClusterID: "c1", From: now.Add(-7 * 24 * time.Hour), To: now}
	weekSec := int64(7 * 24 * 3600)

	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{LogsSummary: &log.Summary{TotalEntries: 5}}}
	x, err := buildLogs(ctx, snapSource{snap: snap}, Request{ClusterID: "c1"})
	if got := spanOf(t, "日志快照", x, err); got != int64(log.SummaryWindow.Seconds()) {
		t.Errorf("日志用快照时 span = %v，want %d", got, int64(log.SummaryWindow.Seconds()))
	}
	r := week
	r.Logs = &model.LogsWindow{Total: 39436}
	x, err = buildLogs(ctx, snapSource{snap: snap}, r)
	if got := spanOf(t, "日志按窗口", x, err); got != weekSec {
		t.Errorf("日志按 7 天现查时 span = %v，want %d", got, weekSec)
	}

	empty := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}
	x, err = buildTraces(ctx, snapSource{snap: empty}, Request{ClusterID: "c1"})
	if got := spanOf(t, "链路快照", x, err); got != int64(apm.SnapshotWindow.Seconds()) {
		t.Errorf("链路用快照时 span = %v", got)
	}
	r = week
	r.APM = &model.APMWindow{Services: []apm.APMService{{Name: "api", Namespace: "shop", SpanCount: 20669, SuccessRate: 0.997, P95Ms: 80}}, Topology: &apm.Topology{}}
	x, err = buildTraces(ctx, snapSource{snap: empty}, r)
	if got := spanOf(t, "链路按窗口", x, err); got != weekSec {
		t.Errorf("链路按 7 天现查时 span = %v", got)
	}

	// 服务三页：现查的那份交给数据源（与页面同一份数），没有数据时的句子带上 span
	win := &model.APMWindow{Services: []apm.APMService{}, Topology: &apm.Topology{}}
	src := &fakeServicesSource{list: &model.ServiceListView{Items: []model.ServiceRow{}}, gmap: &model.ServiceMapView{},
		det: &model.ServiceDetailView{Service: model.ServiceRow{Name: "api", Namespace: "shop", Status: stOK}}}
	r = week
	r.APM = win
	x, err = buildServices(ctx, src, r)
	if got := spanOf(t, "服务列表", x, err); got != weekSec || x.Headline.Code != CodeServicesNone {
		t.Errorf("服务列表按 7 天：%+v", x)
	}
	x, err = buildMap(ctx, src, r)
	if got := spanOf(t, "依赖图", x, err); got != weekSec || x.Headline.Code != CodeMapNone {
		t.Errorf("依赖图按 7 天：%+v", x)
	}
	r.Key = "shop/api"
	if _, err := buildService(ctx, src, r); err != nil {
		t.Fatal(err)
	}
	for i, w := range src.win {
		if w != win {
			t.Errorf("第 %d 次取数没有用现查的时间窗：%v", i, w)
		}
	}
	x, err = buildServices(ctx, &fakeServicesSource{list: &model.ServiceListView{Items: []model.ServiceRow{}}}, Request{ClusterID: "c1"})
	if got := spanOf(t, "服务列表快照", x, err); got != int64(apm.SnapshotWindow.Seconds()) {
		t.Errorf("服务列表用快照时 span = %v", got)
	}

	// 错误两页：与页面同一个对齐后的时间窗
	f := &fakeErrors{list: &model.ErrorGroupList{}, detail: &model.ErrorGroupDetail{}}
	x, err = buildErrors(ctx, f, week)
	if got := spanOf(t, "错误列表", x, err); got != weekSec {
		t.Errorf("错误列表 7 天 span = %v", got)
	}
	r = week
	r.Key = "0123456789abcdef"
	x, err = buildError(ctx, f, nil, r)
	if got := spanOf(t, "错误详情", x, err); got != weekSec {
		t.Errorf("错误详情 7 天 span = %v", got)
	}
}

// 服务详情的结论与详情看同一个环境（不给 = nil，给空串 = 未标环境，原样转给详情）
func TestServiceInsight_SameEnvironmentAsDetail(t *testing.T) {
	ctx := context.Background()
	src := &fakeServicesSource{det: &model.ServiceDetailView{Service: model.ServiceRow{Name: "api", Namespace: "shop"}}}
	dev, none := "dev", ""
	for _, env := range []*string{nil, &dev, &none} {
		if _, err := buildService(ctx, src, Request{ClusterID: "c1", Key: "shop/api", Env: env}); err != nil {
			t.Fatal(err)
		}
	}
	if len(src.envs) != 3 || src.envs[0] != nil || src.envs[1] == nil || *src.envs[1] != "dev" || src.envs[2] == nil || *src.envs[2] != "" {
		t.Errorf("%v", src.envs)
	}
}
