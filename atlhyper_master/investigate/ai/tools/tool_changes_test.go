package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

type fakeChangesReader struct {
	got   model.ChangeListQuery
	items []model.ChangeItem
	total int64
}

func (f *fakeChangesReader) ListChanges(_ context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error) {
	f.got = q
	if f.items == nil {
		return &model.ChangeListResponse{Total: 1, Items: []model.ChangeItem{{
			At: "2026-11-30T05:00:00Z", Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/checkout"},
			Detail: []byte(`{"images":[]}`), Actor: "someone", Source: "k8s",
		}}}, nil
	}
	return &model.ChangeListResponse{Total: f.total, Items: f.items}, nil
}

func TestListChanges_DefaultsAndNoActor(t *testing.T) {
	r := &fakeChangesReader{}
	now := time.Date(2026, 11, 30, 5, 10, 0, 0, time.UTC)
	out, err := listChanges(context.Background(), r, nil, "c1", changesParams{Kinds: []string{"rollout"}}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.got.ClusterID != "c1" || !r.got.From.Equal(now.Add(-180*time.Minute)) || !r.got.To.Equal(now) || r.got.Limit != 30 || r.got.WithActor {
		t.Errorf("查询 %+v", r.got)
	}
	if strings.Contains(out, "someone") || !strings.Contains(out, "Deployment shop/checkout") || !strings.Contains(out, "共 1 条") {
		t.Errorf("输出 %s", out)
	}
}

// 发布的那几条写出之后有没有变差（与总览、变更页同一份）；别的种类、以前没算过的不写
func TestListChanges_SaysHowReleaseWent(t *testing.T) {
	at := time.Now().Add(-6 * time.Minute).UTC().Format(time.RFC3339)
	released := model.ChangeItem{At: at, Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/checkout"}, Detail: []byte(`{"usualAtRelease":{"checkout":[{"metric":"p99Ms","high":400}]}}`), Check: &model.ReleaseCheck{}}
	before := released
	before.Check = nil
	r := &fakeChangesReader{total: 2, items: []model.ChangeItem{released, before}}
	out, err := listChanges(context.Background(), r, nil, "c1", changesParams{}, time.Now(), nil)
	if err != nil || strings.Count(out, "刚发布 6 分钟") != 1 {
		t.Errorf("%s %v", out, err)
	}
}

// 给模型的变更写成话（与变更列表同一份说法），不出种类代码、详情里的字段名与来源代码
func TestListChanges_WrittenAsWords(t *testing.T) {
	item := func(at, kind, key, detail, source string) model.ChangeItem {
		return model.ChangeItem{At: at, Kind: kind, Entity: model.ChangeEntity{Key: key}, Detail: []byte(detail), Source: source}
	}
	r := &fakeChangesReader{total: 25, items: []model.ChangeItem{
		item("2026-12-04T14:53:36Z", "rollout", "shop/deployment/api", `{}`, "k8s"),
		item("2026-12-04T14:53:16Z", "rollout", "shop/deployment/api",
			`{"resourcesChanged":true,"restarted":true,"envChanged":true,"images":[{"container":"web","from":"web:v1","to":"web:v2"}]}`, "k8s"),
		item("2026-12-04T14:53:10Z", "rollout", "shop/statefulset/db", `{"envCount":{"from":3,"to":4}}`, "k8s"),
		item("2026-12-04T14:52:26Z", "scale", "shop/deployment/api", `{"replicas":{"from":1,"to":2}}`, "k8s"),
		item("2026-12-04T14:52:23Z", "command", "shop/deployment/api", `{"action":"set_resources","commandId":"c-9","status":"success"}`, "atlhyper"),
		item("2026-12-04T14:32:50Z", "plan_executed", "shop/deployment/api", `{"change":"set_resources","planId":"plan-1"}`, "atlhyper"),
		item("2026-12-04T14:30:00Z", "plan_rolled_back", "shop/deployment/api", `{"change":"scale","planId":"plan-0"}`, "atlhyper"),
		item("2026-12-04T14:20:00Z", "job_finished", "shop/job/backup-1", `{"result":"failed","durationSeconds":45}`, "k8s"),
		item("2026-12-04T14:10:00Z", "config_changed", "shop/configmap/app", `{"kind":"configmap"}`, "k8s"),
		item("2026-12-04T14:00:00Z", "node_cordoned", "_cluster/node/n1", `{}`, "k8s"),
	}}
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	out, err := listChanges(context.Background(), r, nil, "c1", changesParams{}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"2026-12-04T14:53:36Z · Deployment shop/api · 发布（镜像没变，改的是 Pod 模板里的其它设置（如注解、探针、挂载））",
		"2026-12-04T14:53:16Z · Deployment shop/api · 发布（滚动重启；web 的镜像从 web:v1 换成 web:v2；改了资源申请或上限；改了环境变量（个数没变））",
		"StatefulSet shop/db · 发布（环境变量从 3 个变成 4 个）",
		"Deployment shop/api · 副本数从 1 调到 2",
		"Deployment shop/api · AtlHyper 下发的操作：改 CPU / 内存（成功）",
		"Deployment shop/api · 方案执行：改 CPU / 内存",
		"Deployment shop/api · 方案没达标，已改回：调副本数",
		"Job shop/backup-1 · 跑完了（失败 · 45 秒）",
		"ConfigMap shop/app · 内容改了",
		"节点 n1 · 节点被封锁，不再接新的 Pod",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("缺少 %q：\n%s", want, out)
		}
	}
	for _, marker := range []string{
		"resourcesChanged", "restarted", "envChanged", "envCount", "images", "replicas", "rollout", "scale", "set_resources",
		"plan_executed", "plan_rolled_back", "job_finished", "config_changed", "node_cordoned", "commandId", "planId", "c-9", "plan-1",
		"durationSeconds", "detail", "source", "k8s", "atlhyper", "shop/deployment/api", "_cluster",
	} {
		if strings.Contains(out, marker) {
			t.Errorf("结果里还有内部标记 %q：\n%s", marker, out)
		}
	}
	if !strings.HasPrefix(out, "最近 180 分钟的变更共 25 条，下面是最近的 10 条（新的在前）：\n") {
		t.Errorf("条数：\n%s", out)
	}
}

func TestListChanges_None(t *testing.T) {
	r := &fakeChangesReader{items: []model.ChangeItem{}}
	out, err := listChanges(context.Background(), r, nil, "c1", changesParams{Entity: "shop/deployment/api", SinceMinutes: 60}, time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if out != "Deployment shop/api 最近 60 分钟没有变更" {
		t.Errorf("输出 %q", out)
	}
}

// 设置的修改与来源也写成话给模型（入口事件的起因常是探测配置被改了）
func TestChangesText_SettingsAndOrigin(t *testing.T) {
	out := &model.ChangeListResponse{Total: 2, Items: []model.ChangeItem{
		{At: "2026-11-30T05:01:00Z", Kind: "setting_changed", Origin: "atlhyper", Entity: model.ChangeEntity{Key: "_cluster/host/shop.example.com"},
			Detail: []byte(`{"setting":"probe","op":"update","host":"shop.example.com"}`)},
		{At: "2026-11-30T05:00:00Z", Kind: "scale", Origin: "argocd", Entity: model.ChangeEntity{Key: "shop/deployment/checkout"},
			Detail: []byte(`{"replicas":{"from":2,"to":1},"argoApp":"shop","argoAutomated":false,"argoRevision":"abc1234"}`)},
	}}
	got := changesText("", 60, out, nil)
	for _, want := range []string{
		"对外域名 shop.example.com · 修改了外部探测的配置",
		"Deployment shop/checkout · 副本数从 2 调到 1（来源：Argo CD 手动同步 shop（提交 abc1234））",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
}

// 按一起事件看：每条写明在这起事件这一轮开始前 / 后多久（后端算好，模型不自己拿时刻相减）
func TestListChanges_RelativeToIncidentRound(t *testing.T) {
	r := &fakeChangesReader{total: 3, items: []model.ChangeItem{
		{At: "2026-11-30T05:40:00Z", Kind: "scale", Entity: model.ChangeEntity{Key: "shop/deployment/web"}, Detail: []byte(`{"from":1,"to":2}`)},
		{At: "2026-11-30T05:30:00Z", Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/web"}, Detail: []byte(`{"images":[]}`)},
		{At: "2026-11-30T02:19:00Z", Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/api"}, Detail: []byte(`{"images":[]}`)},
	}}
	anchor := time.Date(2026, 11, 30, 5, 30, 0, 0, time.UTC)
	out, err := listChanges(context.Background(), r, nil, "c1", changesParams{SinceMinutes: 600}, time.Date(2026, 11, 30, 6, 0, 0, 0, time.UTC), &anchor)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"这一轮开始后 10 分钟", "这一轮开始时", "这一轮开始前 3 小时 11 分钟"} {
		if !strings.Contains(out, want) {
			t.Errorf("缺「%s」：\n%s", want, out)
		}
	}
	plain, _ := listChanges(context.Background(), r, nil, "c1", changesParams{SinceMinutes: 600}, time.Date(2026, 11, 30, 6, 0, 0, 0, time.UTC), nil)
	if strings.Contains(plain, "这一轮") {
		t.Errorf("没给事件只写时刻：\n%s", plain)
	}
}
