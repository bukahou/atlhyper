package gateway

import (
	"sort"
	"strings"
	"testing"

	"AtlHyper/api/contract"
)

// 路由表里的每个接口都在规格里；还没补进规格的必须列在 specPending 里并写明原因。
// 新加的路由不补规格就过不了；补进规格后要从这里删掉（还留着也报错），清单只减不增。
// 路由表取可选模块全部打开的那份（FullRouteTable）：按模块条件注册的路由也要过这一关
func TestAPISpec_RoutesInSpec(t *testing.T) {
	doc, err := contract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	inSpec := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			inSpec[strings.ToUpper(method)+" "+path] = true
		}
	}
	var missing []string
	seen := map[string]bool{}
	for _, d := range FullRouteTable() {
		key := d.Method + " " + d.Path
		seen[key] = true
		if inSpec[key] {
			if _, pending := specPending[key]; pending {
				t.Errorf("%s 已经在规格里，从 specPending 里删掉", key)
			}
			continue
		}
		if _, pending := specPending[key]; !pending {
			missing = append(missing, key)
		}
	}
	sort.Strings(missing)
	for _, key := range missing {
		t.Errorf("%s 不在规格里：补进 api/openapi.yaml（暂时补不了的列进 specPending 并写明原因）", key)
	}
	for key := range specPending {
		if !seen[key] {
			t.Errorf("specPending 里的 %s 已不在路由表，删掉", key)
		}
	}
}
