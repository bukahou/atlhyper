package servicenaming

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger/loggertest"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

type fakeStore struct {
	rows    map[[3]string]database.ServiceColor
	listErr error
	failing bool
	writes  int
}

func (f *fakeStore) List(context.Context) ([]database.ServiceColor, error) {
	var out []database.ServiceColor
	for _, r := range f.rows {
		out = append(out, r)
	}
	return out, f.listErr
}

func (f *fakeStore) Upsert(_ context.Context, rows []database.ServiceColor) error {
	if f.failing {
		return errors.New("写不了")
	}
	f.writes++
	for _, r := range rows {
		f.rows[[3]string{r.ClusterID, r.App, r.Service}] = r
	}
	return nil
}

func (f *fakeStore) Delete(_ context.Context, rows []database.ServiceColor) error {
	for _, r := range rows {
		delete(f.rows, [3]string{r.ClusterID, r.App, r.Service})
	}
	return nil
}

func newFakeStore() *fakeStore { return &fakeStore{rows: map[[3]string]database.ServiceColor{}} }

func started(t *testing.T, store *fakeStore, now *time.Time) *Colors {
	t.Helper()
	c := NewColors(store)
	c.now = func() time.Time { return *now }
	if err := c.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return c
}

// shopSnap 应用 shop 的几个正式环境里的服务，忙的在前
func shopSnap(names ...string) *cluster.ClusterSnapshot {
	otel := &cluster.OTelSnapshot{}
	for i, n := range names {
		otel.APMServices = append(otel.APMServices, apm.APMService{Namespace: "shop", K8sNamespace: "shop", Name: n, Environment: "production", RPS: float64(100 - i)})
	}
	return &cluster.ClusterSnapshot{OTel: otel}
}

func colorOf(c *Colors, service string) int { return c.Of("c1")[ColorKey{"shop", service}] }

func TestColors_NewServiceNeverMovesOthers(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	store := newFakeStore()
	c := started(t, store, &now)
	c.EnrichSnapshot("c1", shopSnap("gateway", "media"))
	before := fmt.Sprint(colorOf(c, "gateway"), colorOf(c, "media"))
	c.EnrichSnapshot("c1", shopSnap("auth", "gateway", "media")) // 名字排在前面、也更忙
	if got := fmt.Sprint(colorOf(c, "gateway"), colorOf(c, "media")); got != before {
		t.Errorf("加了一个服务，原来的颜色从 %s 变成 %s", before, got)
	}
	if got := colorOf(c, "auth"); got != 3 {
		t.Errorf("新服务是第 %d 种，want 3（空着的号里最小的）", got)
	}
	// 主控重启：从库里读回，还是原来的
	again := started(t, store, &now)
	again.EnrichSnapshot("c1", shopSnap("media", "auth", "gateway"))
	if got := fmt.Sprint(colorOf(again, "gateway"), colorOf(again, "media"), colorOf(again, "auth")); got != before+" 3" {
		t.Errorf("重启之后颜色是 %s，want %s 3", got, before)
	}
}

func TestColors_EighthIsGreyAndFreedColorIsReused(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	store := newFakeStore()
	c := started(t, store, &now)
	c.EnrichSnapshot("c1", shopSnap("s1", "s2", "s3", "s4", "s5", "s6", "s7", "s8"))
	if got := colorOf(c, "s8"); got != 0 {
		t.Errorf("第八个是第 %d 种，want 0（灰）", got)
	}
	now = now.Add(forgetAfter + time.Hour)
	c.EnrichSnapshot("c1", shopSnap("s1", "s8"))
	now = now.Add(time.Hour)
	c.EnrichSnapshot("c1", shopSnap("s1", "s8", "s9"))
	if got := fmt.Sprint(colorOf(c, "s1"), colorOf(c, "s8"), colorOf(c, "s9")); got != "1 0 2" {
		t.Errorf("很久没见过的让出颜色之后：%s，want 1 0 2（还在的不变，新来的用让出来的）", got)
	}
	if len(store.rows) != 3 {
		t.Errorf("库里还有 %d 行，want 3（很久没见过的删掉）", len(store.rows))
	}
}

func TestColors_WritesOnlyWhenSomethingChanged(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	store := newFakeStore()
	c := started(t, store, &now)
	for range 5 {
		c.EnrichSnapshot("c1", shopSnap("gateway"))
		now = now.Add(time.Hour)
	}
	if store.writes != 1 {
		t.Errorf("五份一样的快照写了 %d 次库，want 1", store.writes)
	}
}

// 应用、服务的名字由应用自己报，可以任意长：太长的那一个不存、留一条提醒，同一批别的照存；它在内存里照样有颜色
func TestColors_TooLongNamesAreNotStored(t *testing.T) {
	_, logs := loggertest.CaptureExport(t)
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	store := newFakeStore()
	c := started(t, store, &now)
	longest, tooLong := strings.Repeat("a", apm.MaxServiceNameLen), strings.Repeat("b", apm.MaxServiceNameLen+1)
	for range 3 {
		c.EnrichSnapshot("c1", shopSnap("gateway", longest, tooLong))
		now = now.Add(time.Hour)
	}
	if _, kept := store.rows[[3]string{"c1", "shop", tooLong}]; kept || len(store.rows) != 2 {
		t.Errorf("应只存下不长的两个：存了 %d 个", len(store.rows))
	}
	if colorOf(c, tooLong) == colorOf(c, "gateway") {
		t.Error("太长的那一个在内存里也要有自己的颜色")
	}
	if got := strings.Count(logs.String(), "length=256"); got != 1 {
		t.Errorf("应提醒一次，写明长度：有 %d 条\n%s", got, logs.String())
	}
}

func TestColors_WriteFailedIsRetried(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	store := newFakeStore()
	c := started(t, store, &now)
	store.failing = true
	c.EnrichSnapshot("c1", shopSnap("gateway"))
	store.failing = false
	c.EnrichSnapshot("c1", shopSnap("gateway"))
	if len(store.rows) != 1 {
		t.Error("没写成的，下一份快照没有再写")
	}
}

// 库没读回来时不分颜色：分了会把记着的盖掉
func TestColors_NotAssignedBeforeLoaded(t *testing.T) {
	store := newFakeStore()
	store.rows[[3]string{"c1", "shop", "media"}] = database.ServiceColor{ClusterID: "c1", App: "shop", Service: "media", Color: 1, LastSeen: time.Now()}
	store.listErr = errors.New("库还没好")
	c := NewColors(store)
	c.EnrichSnapshot("c1", shopSnap("gateway"))
	if len(c.Of("c1")) != 0 || store.writes != 0 {
		t.Fatalf("没读回来就分了颜色：%v", c.Of("c1"))
	}
	store.listErr = nil
	c.EnrichSnapshot("c1", shopSnap("gateway"))
	if got := colorOf(c, "gateway"); got != 2 {
		t.Errorf("读回来之后 gateway 是第 %d 种，want 2（1 是 media 的）", got)
	}
}

func TestDirectory_SevenDaysAndK8sNames(t *testing.T) {
	snap := shopSnap("shop-gateway", "shop-media")
	snap.OTel.KnownServiceEnvs = []apm.KnownServiceEnv{{Namespace: "shop", Name: "shop-gateway", Environment: "production", K8sNamespace: "shop"}, {Namespace: "shop", Name: "shop-night", Environment: "production", K8sNamespace: "shop"}}
	snap.Services = []cluster.Service{{Selector: map[string]string{"app": "web"}}, {}}
	snap.Services[0].Summary.Namespace, snap.Services[0].Summary.Name = "shop", "shop-web"
	snap.Services[1].Summary.Namespace, snap.Services[1].Summary.Name = "shop", "no-selector"
	got := Directory(snap, map[ColorKey]int{{"shop", "shop-gateway"}: 4})
	names := ""
	for _, v := range got.Services {
		names += fmt.Sprintf("%s=%s:%d ", v.Name, v.Short, v.Color)
	}
	if want := "shop-gateway=gateway:4 shop-media=media:0 shop-night=night:0 shop-web=web:0 "; names != want {
		t.Errorf("服务清单 %s\nwant %s", names, want)
	}
	if len(got.Environments) != 1 || got.Environments[0].Services != 3 {
		t.Errorf("环境 %+v，want 正式一组三个服务", got.Environments)
	}
}

// 刚启动的那份快照里还没有请求数：说不出谁忙，先都是灰的，等有数的那一份再分；分好的不再动
func TestColors_WaitsForRequestCounts(t *testing.T) {
	c := NewColors(newFakeStore())
	quiet := []Seen{{Namespace: "shop", Name: "shop-auth", Traced: true}, {Namespace: "shop", Name: "shop-web", Traced: true}}
	if write, _ := c.observe("c1", quiet); len(write) != 0 || len(c.Of("c1")) != 0 {
		t.Fatalf("没有请求数就分了：%v", c.Of("c1"))
	}
	busy := []Seen{{Namespace: "shop", Name: "shop-web", Traced: true, RPS: 9}, {Namespace: "shop", Name: "shop-auth", Traced: true}}
	c.observe("c1", busy)
	first := c.Of("c1")
	if first[ColorKey{App: "shop", Service: "shop-web"}] != 1 || first[ColorKey{App: "shop", Service: "shop-auth"}] != 2 {
		t.Errorf("忙的先取：%v", first)
	}
	c.observe("c1", quiet)
	if again := c.Of("c1"); !maps.Equal(first, again) {
		t.Errorf("分好的动了：%v → %v", first, again)
	}
}
