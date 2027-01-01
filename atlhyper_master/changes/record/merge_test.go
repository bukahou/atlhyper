package record

import (
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 一分钟内的两次发布合成一行：换到哪一版也跟着是最后那一版
func TestMergeRollouts_Version(t *testing.T) {
	got := MergeRollouts([]model.ChangeItem{
		rolloutAt(1, "shop/deployment/web", "shop", "dev-1111111", "dev-2222222"),
		rolloutAt(0.5, "shop/deployment/web", "shop", "dev-2222222", "dev-3333333"),
	})
	if len(got) != 1 || got[0].Version == nil || got[0].Version.From != "1111111" || got[0].Version.To != "3333333" {
		t.Fatalf("%+v", got)
	}
}

// 几次发布合成一行：名单（改到的 sidecar、改了哪几类、改过它的客户端）里重复的只写一次，按名字排；镜像的前后照旧接起来
func TestMergeDetail_Lists(t *testing.T) {
	for _, c := range []struct{ name, a, b, want string }{
		{"sidecar",
			`{"images":[{"container":"store","from":"v1","to":"v2"}],"sidecars":["store"]}`,
			`{"images":[{"container":"store","from":"v2","to":"v3"}],"sidecars":["proxy","store"]}`,
			`{"images":[{"container":"store","from":"v1","to":"v2"},{"container":"store","from":"v2","to":"v3"}],"sidecars":["proxy","store"]}`},
		{"改了哪几类", `{"parts":["probes","volumes"]}`, `{"parts":["command","probes"]}`, `{"parts":["command","probes","volumes"]}`},
		{"客户端", `{"clients":["helm"]}`, `{"clients":["helm"]}`, `{"clients":["helm"]}`},
		{"两边都没有", `{"images":[],"parts":[]}`, `{"images":[],"parts":[]}`, `{"images":[],"parts":[]}`},
		{"一边的镜像是空的", `{"images":[]}`, `{"images":[{"container":"web","from":"a","to":"b"}]}`, `{"images":[{"container":"web","from":"a","to":"b"}]}`},
	} {
		if got := string(mergeDetail(json.RawMessage(c.a), json.RawMessage(c.b))); got != c.want {
			t.Errorf("%s：得到 %s\nwant %s", c.name, got, c.want)
		}
	}
}

// 合成的那一行写成话：同一句只写一遍
func TestMergeRollouts_SaidOnce(t *testing.T) {
	first := model.ChangeItem{Kind: KindRollout, At: "2026-12-01T00:00:00Z", Origin: OriginUnknown, Detail: json.RawMessage(`{"parts":["probes"],"sidecars":["store"]}`)}
	second := first
	second.At = "2026-12-01T00:00:30Z"
	second.Detail = json.RawMessage(`{"parts":["probes"],"sidecars":["proxy","store"]}`)
	merged := MergeRollouts([]model.ChangeItem{first, second})
	if len(merged) != 1 {
		t.Fatalf("应合成一行：%d", len(merged))
	}
	_, sub := Describe(merged[0])
	if got, want := strings.Join(sub, "|"), "改了健康检查（探针）|改到了 sidecar：proxy、store|来源：认不出是谁改的"; got != want {
		t.Errorf("得到 %s\nwant %s", got, want)
	}
}
