package cluster

import "testing"

// 认对象归哪个 Argo 应用：注解优先（带命名空间前缀的也认）；标签要有同名应用才算（Helm 也打这个标签）
func TestArgoOwner(t *testing.T) {
	s := &ClusterSnapshot{ArgoApps: []ArgoApp{{Namespace: "argocd", Name: "shop-dev", AutoSync: true, SelfHeal: true}, {Namespace: "team", Name: "billing"}}}
	if a, known := s.ArgoOwner(map[string]string{ArgoTrackingAnnotation: "shop-dev:apps/Deployment:shop/web"}, nil); !known || a.Name != "shop-dev" || !a.SelfHeal {
		t.Errorf("注解：%+v %v", a, known)
	}
	if a, known := s.ArgoOwner(map[string]string{ArgoTrackingAnnotation: "team_billing:apps/Deployment:billing/api"}, nil); !known || a.Namespace != "team" {
		t.Errorf("带命名空间前缀的注解：%+v %v", a, known)
	}
	if a, known := s.ArgoOwner(map[string]string{ArgoTrackingAnnotation: "other:apps/Deployment:x/y"}, nil); known || a == nil || a.Name != "other" {
		t.Errorf("注解指向读不到的应用：归 Argo 管但策略不知道 %+v %v", a, known)
	}
	if a, known := s.ArgoOwner(nil, map[string]string{ArgoInstanceLabel: "shop-dev"}); !known || a.Name != "shop-dev" {
		t.Errorf("标签：%+v %v", a, known)
	}
	if a, _ := s.ArgoOwner(nil, map[string]string{ArgoInstanceLabel: "my-helm-release"}); a != nil {
		t.Errorf("没有同名应用的标签（Helm 打的）不算：%+v", a)
	}
}

// 几个命名空间里有同名的应用：分不清归哪一个，按「归 Argo 管、策略不知道」，不挑排在前面的那个；带命名空间前缀的分得清
func TestArgoOwner_SameNameApps(t *testing.T) {
	for _, order := range [][]ArgoApp{
		{{Namespace: "argocd", Name: "shop", SelfHeal: true}, {Namespace: "team", Name: "shop"}},
		{{Namespace: "team", Name: "shop"}, {Namespace: "argocd", Name: "shop", SelfHeal: true}},
	} {
		s := &ClusterSnapshot{ArgoApps: order}
		for name, marks := range map[string][2]map[string]string{
			"注解": {{ArgoTrackingAnnotation: "shop:apps/Deployment:shop/web"}, nil},
			"标签": {nil, {ArgoInstanceLabel: "shop"}},
		} {
			if a, known := s.ArgoOwner(marks[0], marks[1]); known || a == nil || a.Name != "shop" {
				t.Errorf("%s：%+v %v", name, a, known)
			}
		}
		if a, known := s.ArgoOwner(map[string]string{ArgoTrackingAnnotation: "argocd_shop:apps/Deployment:shop/web"}, nil); !known || !a.SelfHeal {
			t.Errorf("带命名空间的分得清：%+v %v", a, known)
		}
	}
}
