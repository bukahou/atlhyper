package codelocate

import (
	"context"
	"errors"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

func envPtr(s string) *string { return &s }

// envRelease 一个环境：服务 shop/checkout@Env 落在 K8s 命名空间 shop-<Env> 的 Deployment checkout 上，跑镜像 Digest
type envRelease struct{ Env, Digest string }

// multiEnvLocator 服务 shop/checkout 的几个环境（镜像标注：digA → shaLive，digB → shaOld，同一个仓库；digC → 另一个仓库）；
// 每个环境另有一个 K8s Service checkout-svc（与链路里的名字不同）选中它的 Pod
func multiEnvLocator(t *testing.T, host codehost.CodeHost, envs ...envRelease) *Locator {
	t.Helper()
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}
	for _, e := range envs {
		one := svcSnap("shop", "checkout", e.Env, "shop-"+e.Env, nil, "ghcr.io/example-org/checkout:"+e.Env, e.Digest)
		for i := range one.Pods {
			one.Pods[i].Labels = map[string]string{"app": "checkout"}
		}
		snap.Pods = append(snap.Pods, one.Pods...)
		snap.ReplicaSets = append(snap.ReplicaSets, one.ReplicaSets...)
		snap.OTel.APMServices = append(snap.OTel.APMServices, one.OTel.APMServices...)
		snap.Services = append(snap.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: "shop-" + e.Env, Name: "checkout-svc"},
			Selector: map[string]string{"app": "checkout"}})
	}
	images := mapImages{
		digA: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/example-repo", Revision: shaLive},
		digB: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/example-repo", Revision: shaOld},
	}
	l, _ := newTestLocator(snap, images)
	l.d.Code, l.d.History, l.d.Visibility = host, fakeHistory{}, fakeVisibility(false)
	return l
}

func codeFileHost() *fakeHost {
	return &fakeHost{order: []string{shaOld, shaLive}, files: map[string]string{"internal/checkout/api.go": "package checkout\n"}}
}

// 按服务读代码用哪个环境：不给时只有一个就用它、几个环境代码相同也用；几个环境代码不同时不替调用方挑，列出各环境与线上提交；
// 给错环境时列出有哪几个；真的没见过才说没见过。K8s Service 名与链路里的名字都认
func TestResolve_WhichEnvironment(t *testing.T) {
	dev, prod := envRelease{"dev", digA}, envRelease{"prod", digB}
	cases := []struct {
		name          string
		envs          []envRelease
		namespace     string
		service       string
		env           *string
		want          error
		sha, resolved string
		listed        []string
	}{
		{name: "不给，只有一个环境", envs: []envRelease{dev}, service: "checkout", sha: shaLive, resolved: "dev"},
		{name: "不给，两个环境代码相同", envs: []envRelease{dev, {"prod", digA}}, service: "checkout", sha: shaLive, resolved: "dev"},
		{name: "不给，两个环境代码不同", envs: []envRelease{dev, prod}, service: "checkout", want: ErrEnvironmentRequired, listed: []string{"dev:3333333", "prod:1111111"}},
		{name: "给对环境", envs: []envRelease{dev, prod}, service: "checkout", env: envPtr("prod"), sha: shaOld, resolved: "prod"},
		{name: "给错环境", envs: []envRelease{dev, prod}, service: "checkout", env: envPtr("staging"), want: ErrEnvironmentUnknown, listed: []string{"dev:3333333", "prod:1111111"}},
		{name: "给了空环境、这个服务都报了环境", envs: []envRelease{dev}, service: "checkout", env: envPtr(""), want: ErrEnvironmentUnknown, listed: []string{"dev:3333333"}},
		{name: "真的没见过", envs: []envRelease{dev, prod}, service: "nope", want: ErrServiceNotFound},
		{name: "K8s Service 名，它落在哪个环境就是哪个", envs: []envRelease{dev, prod}, namespace: "shop-prod", service: "checkout-svc", sha: shaOld, resolved: "prod"},
		{name: "K8s Service 名，给错环境", envs: []envRelease{dev, prod}, namespace: "shop-prod", service: "checkout-svc", env: envPtr("dev"), want: ErrEnvironmentUnknown, listed: []string{"prod:1111111"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.namespace == "" {
				c.namespace = "shop"
			}
			l := multiEnvLocator(t, codeFileHost(), c.envs...)
			got, err := l.Resolve(context.Background(), CodeTarget{ClusterID: "cluster-a", Namespace: c.namespace, Service: c.service, Env: c.env})
			if !errors.Is(err, c.want) || (c.want == nil && err != nil) {
				t.Fatalf("错误：%v，应为 %v", err, c.want)
			}
			if c.want == nil {
				if got.SHA != c.sha || got.Service != (ServiceID{"shop", "checkout", c.resolved}) {
					t.Fatalf("读的是 %+v，应为 %s @ %s", got, c.resolved, c.sha)
				}
				return
			}
			var listed []string
			var ee *ServiceEnvError
			if errors.As(err, &ee) {
				for _, e := range ee.Environments {
					listed = append(listed, e.Environment+":"+e.Revision)
				}
			}
			if !slices.Equal(listed, c.listed) {
				t.Errorf("列出的环境：%v，应为 %v", listed, c.listed)
			}
		})
	}
}

// 按服务读的每个入口（片段、提交、修改历史、工具用的认仓库、代码来源详情）都经同一处认环境：同一种情况同一种错误
func TestServiceReads_ShareEnvironmentRule(t *testing.T) {
	ctx := context.Background()
	reads := map[string]func(*Locator, CodeTarget) error{
		"片段": func(l *Locator, tg CodeTarget) error {
			_, err := l.Snippet(ctx, tg, "internal/checkout/api.go", 1, 0, 0)
			return err
		},
		"提交": func(l *Locator, tg CodeTarget) error { _, err := l.CommitDetail(ctx, tg, shaLive); return err },
		"修改历史": func(l *Locator, tg CodeTarget) error {
			_, err := l.PathHistory(ctx, tg, "internal/checkout/api.go", 5)
			return err
		},
		"认仓库与提交": func(l *Locator, tg CodeTarget) error { _, err := l.Resolve(ctx, tg); return err },
		"代码来源详情": func(l *Locator, tg CodeTarget) error {
			_, err := l.Source(ctx, tg.ClusterID, tg.Namespace, tg.Service, tg.Env)
			return err
		},
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			l := multiEnvLocator(t, codeFileHost(), envRelease{"dev", digA}, envRelease{"prod", digB})
			tg := CodeTarget{ClusterID: "cluster-a", Namespace: "shop", Service: "checkout"}
			if err := read(l, tg); !errors.Is(err, ErrEnvironmentRequired) {
				t.Errorf("几个环境代码不同、不给环境：%v", err)
			}
			tg.Env = envPtr("staging")
			if err := read(l, tg); !errors.Is(err, ErrEnvironmentUnknown) {
				t.Errorf("给错环境：%v", err)
			}
			tg.Env = envPtr("dev")
			if err := read(l, tg); err != nil {
				t.Errorf("给对环境：%v", err)
			}
			if err := read(l, CodeTarget{ClusterID: "cluster-a", Namespace: "shop", Service: "nope"}); !errors.Is(err, ErrServiceNotFound) {
				t.Errorf("没见过的服务：%v", err)
			}
			one := multiEnvLocator(t, codeFileHost(), envRelease{"dev", digA})
			if err := read(one, CodeTarget{ClusterID: "cluster-a", Namespace: "shop", Service: "checkout"}); err != nil {
				t.Errorf("只有一个环境、不给环境：%v", err)
			}
		})
	}
}

// 「代码来源」工具按服务列：不给环境时各环境都列；给错环境、没见过的服务与读代码是同一种错误；K8s Service 名认到同一行
func TestServiceSources(t *testing.T) {
	ctx := context.Background()
	l := multiEnvLocator(t, codeFileHost(), envRelease{"dev", digA}, envRelease{"prod", digB})
	envsOf := func(rows []model.ServiceCodeSource) (out []string) {
		for _, r := range rows {
			out = append(out, r.Environment+":"+r.Readable)
		}
		return out
	}
	rows, err := l.ServiceSources(ctx, "cluster-a", "shop", "checkout", nil)
	if err != nil || !slices.Equal(envsOf(rows), []string{"dev:ok", "prod:ok"}) {
		t.Errorf("各环境都列、写能不能读：%v %v", envsOf(rows), err)
	}
	if rows, err = l.ServiceSources(ctx, "cluster-a", "shop-prod", "checkout-svc", nil); err != nil || !slices.Equal(envsOf(rows), []string{"prod:ok"}) {
		t.Errorf("K8s Service 名：%v %v", envsOf(rows), err)
	}
	if _, err = l.ServiceSources(ctx, "cluster-a", "shop", "checkout", envPtr("staging")); !errors.Is(err, ErrEnvironmentUnknown) {
		t.Errorf("给错环境：%v", err)
	}
	if _, err = l.ServiceSources(ctx, "cluster-a", "shop", "nope", nil); !errors.Is(err, ErrServiceNotFound) {
		t.Errorf("没见过：%v", err)
	}
}
