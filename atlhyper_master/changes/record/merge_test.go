package record

import (
	"encoding/json"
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

// 几次发布都改到同一个 sidecar：名单里只写一次，按名字排；镜像的前后照旧接起来
func TestMergeDetail_SidecarNames(t *testing.T) {
	a := json.RawMessage(`{"images":[{"container":"store","from":"v1","to":"v2"}],"sidecars":["store"]}`)
	b := json.RawMessage(`{"images":[{"container":"store","from":"v2","to":"v3"}],"sidecars":["proxy","store"]}`)
	want := `{"images":[{"container":"store","from":"v1","to":"v2"},{"container":"store","from":"v2","to":"v3"}],"sidecars":["proxy","store"]}`
	if got := string(mergeDetail(a, b)); got != want {
		t.Errorf("得到 %s\nwant %s", got, want)
	}
}
