package k8s

import (
	"slices"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/model_v3/cluster"
)

// 规格里采集情况的状态与原因，与 model_v3/cluster 的常量是同一组（前端与模型据它判，两边不能各写一份）
func TestListCollectionSpecEnums(t *testing.T) {
	doc, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	ref, ok := doc.Components.Schemas["K8sListCollection"]
	if !ok {
		t.Fatal("规格里没有 K8sListCollection")
	}
	enum := func(prop string) []string {
		var out []string
		for _, v := range ref.Value.Properties[prop].Value.Enum {
			out = append(out, v.(string))
		}
		slices.Sort(out)
		return out
	}
	wantState := []string{cluster.CollectionCollected, cluster.CollectionNotCollected, cluster.CollectionReused}
	wantReason := []string{cluster.CollectionReasonAgentSilent, cluster.CollectionReasonNoPermission, cluster.CollectionReasonNotReported}
	slices.Sort(wantState)
	slices.Sort(wantReason)
	if got := enum("state"); !slices.Equal(got, wantState) {
		t.Errorf("state：规格 %v，代码 %v", got, wantState)
	}
	if got := enum("reason"); !slices.Equal(got, wantReason) {
		t.Errorf("reason：规格 %v，代码 %v", got, wantReason)
	}
}
