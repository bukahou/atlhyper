package charttest

import (
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/util/yaml"
)

// HTTPRoute 里 K8s 会自己补上的默认值都写出来：不写的话集群里的总比清单多几项，Argo CD 一直显示没有同步。
// 用户在 parentRefs 里自己写了的（连同写成空的 group）照用户的
func TestHTTPRoute_WritesDefaults(t *testing.T) {
	ms := mustRender(t, render{values: `
secrets: { existingSecret: own }
gateway:
  enabled: true
  parentRefs:
    - { name: public, namespace: gateways }
    - { group: "", kind: Service, name: shop, port: 80 }
`})
	type object = map[string]any
	want := object{
		"parentRefs": []any{
			object{"group": "gateway.networking.k8s.io", "kind": "Gateway", "name": "public", "namespace": "gateways"},
			object{"group": "", "kind": "Service", "name": "shop", "port": float64(80)},
		},
		"rules": []any{object{
			"matches":     []any{object{"path": object{"type": "PathPrefix", "value": "/"}}},
			"backendRefs": []any{object{"group": "", "kind": "Service", "name": releaseName + "-controller", "port": float64(8080), "weight": float64(1)}},
		}},
	}
	for _, m := range ms {
		if m.kind != "HTTPRoute" {
			continue
		}
		var got struct{ Spec object }
		if err := yaml.Unmarshal([]byte(m.text), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Spec, want) {
			t.Errorf("要的是\n%v\n渲染出来\n%v", want, got.Spec)
		}
		return
	}
	t.Fatal("没有 HTTPRoute")
}
