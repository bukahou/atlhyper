package changes

import (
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
