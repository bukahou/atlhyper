package changes

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

var rowsNow = time.Date(2027, 2, 1, 3, 0, 0, 0, time.UTC)

// rolloutAt 几分钟前的一次发布：工作负载 key 换到 to；app 是对象归的 Argo 应用（空 = 不是 Argo 同步的）
func rolloutAt(minutesAgo float64, key, app, from, to string) model.ChangeItem {
	name := key[strings.LastIndex(key, "/")+1:]
	detail, _ := json.Marshal(map[string]any{"argoApp": app, "images": []map[string]string{{
		"container": name, "from": "registry.example.com/example-org/" + name + ":" + from, "to": "registry.example.com/example-org/" + name + ":" + to}}})
	it := model.ChangeItem{ID: fmt.Sprintf("%s@%v", name, minutesAgo), Kind: KindRollout, Detail: detail,
		At: database.Stamp(rowsNow.Add(-time.Duration(minutesAgo * float64(time.Minute))))}
	it.Entity = model.ChangeEntity{Key: key, Kind: "deployment", Namespace: key[:strings.Index(key, "/")], Name: name}
	it.Version = VersionOf(detail)
	return it
}

func TestVersionOf(t *testing.T) {
	image := func(pairs ...string) json.RawMessage {
		list := []map[string]string{}
		for i := 0; i < len(pairs); i += 3 {
			list = append(list, map[string]string{"container": pairs[i], "from": pairs[i+1], "to": pairs[i+2]})
		}
		b, _ := json.Marshal(map[string]any{"images": list})
		return b
	}
	cases := []struct {
		name     string
		detail   json.RawMessage
		from, to string // 都为空 = 给不出版本
	}{
		{"标签末尾是提交号：两版共同的前缀不写", image("web", "r.example.com/a/web:dev-2d63177", "r.example.com/a/web:dev-cd2e042"), "2d63177", "cd2e042"},
		{"版本号不同时留着", image("web", "a/web:3.5.5-1111111", "a/web:3.5.6-abc1234"), "3.5.5-1111111", "3.5.6-abc1234"},
		{"不是提交号：标签原样", image("db", "postgres:16.1-alpine", "postgres:16.2-alpine"), "16.1-alpine", "16.2-alpine"},
		{"日期标签的共同前缀不能去掉", image("db", "a/db:2027-01-30", "a/db:2027-02-01"), "2027-01-30", "2027-02-01"},
		{"只有摘要：前 12 位", image("db", "a/db@sha256:"+strings.Repeat("a", 64), "a/db@sha256:"+strings.Repeat("b", 64)), strings.Repeat("a", 12), strings.Repeat("b", 12)},
		{"同一个容器连着换了两版：从第一版到最后一版", image("web", "a/web:v1", "a/web:v2", "web", "a/web:v2", "a/web:v3"), "v1", "v3"},
		{"几个容器：取第一个", image("web", "a/web:v1", "a/web:v2", "sidecar", "a/proxy:v7", "a/proxy:v8"), "v1", "v2"},
		{"标签没变、换了镜像仓库", image("web", "a.example.com/web:v1", "b.example.com/web:v1"), "", ""},
		{"没换镜像", json.RawMessage(`{"envChanged":true}`), "", ""},
		{"内容坏了", json.RawMessage(`nope`), "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := VersionOf(c.detail)
			if c.to == "" {
				if v != nil {
					t.Fatalf("应给不出版本：%+v", v)
				}
				return
			}
			if v == nil || v.From != c.from || v.To != c.to {
				t.Fatalf("%+v，want %s → %s", v, c.from, c.to)
			}
		})
	}
}

func TestReleaseRows_OneReleaseOneRow(t *testing.T) {
	items := []model.ChangeItem{
		rolloutAt(10, "shop/deployment/shop-web", "shop-dev", "dev-1111111", "dev-abc1234"),
		{ID: "job", Kind: KindJobFinished, At: database.Stamp(rowsNow.Add(-11 * time.Minute)), Entity: model.ChangeEntity{Key: "batch/cronjob/report", Name: "report"}, Detail: json.RawMessage("{}")},
		rolloutAt(12, "shop/deployment/shop-controller", "shop-dev", "dev-1111111", "dev-abc1234"),
		rolloutAt(13, "shop/deployment/other", "other-app", "dev-1111111", "dev-abc1234"), // 另一个应用
		rolloutAt(40, "shop/deployment/shop-web", "shop-dev", "dev-0000000", "dev-1111111"),
		rolloutAt(41, "shop/deployment/shop-controller", "shop-dev", "dev-0000001", "dev-1111111"),
	}
	rows := ReleaseRows(items)
	if got := rowIDs(rows); got != "shop-web@10+shop-controller@12 | job | other@13 | shop-web@40+shop-controller@41" {
		t.Fatalf("行：%s", got)
	}
	first := rows[0]
	if first.At != items[0].At || first.ID != items[0].ID {
		t.Errorf("时刻与编号取最晚的那个组件：%+v", first)
	}
	if r := first.Release; r == nil || r.App != "shop-dev" || strings.Join(r.Components, ",") != "controller,web" || r.Version.From != "1111111" || r.Version.To != "abc1234" {
		t.Errorf("发布 %+v", first.Release)
	}
	if rows[1].Release != nil || rows[2].Release != nil {
		t.Error("只有一条的不是一组")
	}
	// 几个组件从不同的版本换过来：不写从哪一版
	if r := rows[3].Release; r == nil || r.Version.From != "" || r.Version.To != "1111111" {
		t.Errorf("从不同的版本换过来 %+v", r)
	}
}

// sidecarRolloutAt 几分钟前的一次发布，主容器没换、只有 sidecar 换了镜像
func sidecarRolloutAt(minutesAgo float64, key, app string, sidecars ...[3]string) model.ChangeItem {
	it := rolloutAt(minutesAgo, key, app, "", "")
	var images []map[string]string
	var names []string
	for _, c := range sidecars {
		images, names = append(images, map[string]string{"container": c[0], "from": "registry.example.com/example-org/" + c[0] + ":" + c[1], "to": "registry.example.com/example-org/" + c[0] + ":" + c[2]}), append(names, c[0])
	}
	it.Detail, _ = json.Marshal(map[string]any{"argoApp": app, "images": images, "sidecars": names})
	SetVersions(&it)
	return it
}

// 自己的程序放在 sidecar 里的组件（主容器是别人的镜像）：换到同一版时与别的组件是同一次发布；单独一行时写是哪个容器、从哪版到哪版
func TestReleaseRows_SidecarOnly(t *testing.T) {
	station := sidecarRolloutAt(11, "shop/deployment/shop-station", "shop-dev", [3]string{"station", "dev-1111111", "dev-abc1234"})
	if station.Version != nil || station.SidecarVersion == nil || *station.SidecarVersion != (model.ChangeSidecarVersion{Container: "station", From: "1111111", To: "abc1234"}) {
		t.Fatalf("服务的版本仍只看主容器，sidecar 的另给：%+v %+v", station.Version, station.SidecarVersion)
	}
	web := rolloutAt(10, "shop/deployment/shop-web", "shop-dev", "dev-1111111", "dev-abc1234")
	rows := ReleaseRows([]model.ChangeItem{web, station})
	if len(rows) != 1 || rows[0].Release == nil || strings.Join(rows[0].Release.Components, ",") != "station,web" || rows[0].Release.Version != (model.ChangeVersion{From: "1111111", To: "abc1234"}) || rows[0].Release.Container != "" {
		t.Errorf("同一次发布：%s %+v", rowIDs(rows), rows[0].Release)
	}
	// 注入的代理一起升级：合成一行，写明换的是代理，不当成应用的版本
	proxy := [3]string{"proxy", "v1", "v2"}
	rows = ReleaseRows([]model.ChangeItem{sidecarRolloutAt(1, "shop/deployment/web", "shop", proxy), sidecarRolloutAt(2, "shop/deployment/api", "shop", proxy)})
	if len(rows) != 1 || rows[0].Release.Container != "proxy" || rows[0].Release.Version.To != "v2" {
		t.Errorf("只换了代理：%s %+v", rowIDs(rows), rows[0].Release)
	}
	// 几个 sidecar 各换各的：说不出一个版本
	if two := sidecarRolloutAt(1, "shop/deployment/web", "shop", proxy, [3]string{"store", "v7", "v8"}); two.SidecarVersion != nil {
		t.Errorf("%+v", two.SidecarVersion)
	}
	// 主容器也换了：只说主容器的
	both := rolloutAt(1, "shop/deployment/web", "shop", "v1", "v2")
	both.Detail = json.RawMessage(`{"images":[{"container":"web","from":"a/web:v1","to":"a/web:v2"},{"container":"proxy","from":"a/p:v7","to":"a/p:v8"}],"sidecars":["proxy"]}`)
	if SetVersions(&both); both.Version == nil || both.SidecarVersion != nil {
		t.Errorf("%+v %+v", both.Version, both.SidecarVersion)
	}
}

func TestReleaseRows_KeepsApart(t *testing.T) {
	cases := map[string][]model.ChangeItem{
		"隔得太久": {rolloutAt(1, "shop/deployment/web", "shop", "v1", "v2"), rolloutAt(1+ReleaseWithin.Minutes()+1, "shop/deployment/api", "shop", "v1", "v2")},
		"版本不同": {rolloutAt(1, "shop/deployment/web", "shop", "v1", "v2"), rolloutAt(2, "shop/deployment/api", "shop", "v1", "v3")},
		"同一个组件换过去又换回来再换过去":     {rolloutAt(1, "shop/deployment/web", "shop", "v1", "v2"), rolloutAt(3, "shop/deployment/web", "shop", "v1", "v2")},
		"不是 Argo 同步的、在不同的命名空间": {rolloutAt(1, "shop/deployment/web", "", "v1", "v2"), rolloutAt(2, "demo/deployment/web", "", "v1", "v2")},
	}
	for name, items := range cases {
		if rows := ReleaseRows(items); len(rows) != 2 {
			t.Errorf("%s：合成了 %s", name, rowIDs(rows))
		}
	}
	if rows := ReleaseRows([]model.ChangeItem{rolloutAt(1, "shop/deployment/web", "", "v1", "v2"), rolloutAt(2, "shop/deployment/api", "", "v1", "v2")}); len(rows) != 1 || rows[0].Release.App != "shop" {
		t.Errorf("不是 Argo 同步的按命名空间合：%s", rowIDs(rows))
	}
	if rows := ReleaseRows(nil); rows == nil || len(rows) != 0 {
		t.Error("没有变更时是空列表")
	}
}

func rowIDs(rows []model.ChangeRow) string {
	out := []string{}
	for _, r := range rows {
		ids := []string{}
		for _, it := range r.Items {
			ids = append(ids, it.ID)
		}
		out = append(out, strings.Join(ids, "+"))
	}
	return strings.Join(out, " | ")
}
