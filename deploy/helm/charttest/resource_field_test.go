package charttest

import (
	"testing"

	"k8s.io/apimachinery/pkg/util/yaml"
)

// K8s 存 resourceFieldRef 时总会带上 divisor（清单里不写就存成 "0"）。清单里不写的话，
// 拿清单与集群里存的逐字段比的工具（Argo CD 等）会一直显示这个对象不同步
func TestResourceFieldRef_DivisorWritten(t *testing.T) {
	for name, r := range variants(t) {
		found := 0
		for _, m := range mustRender(t, r) {
			var object any
			if err := yaml.Unmarshal([]byte(m.text), &object); err != nil {
				t.Fatalf("%s 的 %s/%s: %v", name, m.kind, m.name, err)
			}
			for _, ref := range resourceFieldRefs(object) {
				found++
				if _, written := ref["divisor"]; !written {
					t.Errorf("%s 的 %s/%s：resourceFieldRef %v 没写 divisor", name, m.kind, m.name, ref)
				}
			}
		}
		if name == "full" && found == 0 {
			t.Errorf("full 里一处 resourceFieldRef 都没找到：这条测试没在看东西")
		}
	}
}

// resourceFieldRefs 一个对象里所有的 resourceFieldRef
func resourceFieldRefs(node any) (refs []map[string]any) {
	switch v := node.(type) {
	case map[string]any:
		for key, child := range v {
			if ref, ok := child.(map[string]any); ok && key == "resourceFieldRef" {
				refs = append(refs, ref)
				continue
			}
			refs = append(refs, resourceFieldRefs(child)...)
		}
	case []any:
		for _, child := range v {
			refs = append(refs, resourceFieldRefs(child)...)
		}
	}
	return refs
}
