package codelocate

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

type memRegs struct{ rows []database.CodeRegistration }

func (m *memRegs) List(context.Context) ([]database.CodeRegistration, error) { return m.rows, nil }
func (m *memRegs) Upsert(_ context.Context, rows []database.CodeRegistration) error {
	m.rows = append(m.rows, rows...)
	return nil
}
func (m *memRegs) Delete(_ context.Context, ns, svc string, env *string) (bool, error) {
	for i, r := range m.rows {
		if r.Namespace == ns && r.Service == svc && sameEnv(r.Env, env) {
			m.rows = append(m.rows[:i], m.rows[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

type mapImages map[string]imagemeta.Meta

func (m mapImages) Lookup(digest string, _ imagemeta.Platform) (imagemeta.Meta, bool) {
	v, ok := m[digest]
	return v, ok
}

type fakeReadable map[string]string

func (f fakeReadable) Readability(_ context.Context, repo string) string {
	if v, ok := f[repo]; ok {
		return v
	}
	return model.CodeReadableOK
}

// svcSnap 一个服务 ns/name@env 落在 k8sNs 的 Deployment name 上，Pod 各跑各的镜像；带体检结果 conf
func svcSnap(ns, name, env, k8sNs string, conf *apm.ServiceConformance, images ...string) *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Name: name + "-1", Namespace: k8sNs, OwnerKind: "Deployment", OwnerName: name}}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: ns, Name: name, Environment: env, K8sNamespace: k8sNs,
			WorkloadKind: "Deployment", WorkloadName: name}}},
	}
	if conf != nil {
		conf.Namespace, conf.Name, conf.Environment = ns, name, env
		snap.OTel.Conformance = &apm.ConformanceReport{Full: true, Services: []apm.ServiceConformance{*conf}}
	}
	for i := 0; i < len(images); i += 2 {
		snap.Pods = append(snap.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: k8sNs, Name: name + "-1-" + string(rune('a'+i/2)), OwnerKind: "ReplicaSet", OwnerName: name + "-1"},
			Containers: []cluster.PodContainerDetail{{Name: "app", SpecImage: images[i], Image: images[i], ImageID: "ghcr.io/example-org/" + name + "@" + images[i+1]}}})
	}
	return snap
}

func newTestLocator(snap *cluster.ClusterSnapshot, images mapImages, regs ...database.CodeRegistration) (*Locator, *memRegs) {
	store := &memRegs{rows: regs}
	l := NewCodeLocator(Deps{Snapshots: fakeSnaps{"cluster-a": snap}, Registrations: store, Images: images, Readability: fakeReadable{"example-org/private": model.CodeReadablePrivateNotAllowed}})
	l.now = func() time.Time { return time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC) }
	return l, store
}

func reg(ns, svc, repo string) database.CodeRegistration {
	return database.CodeRegistration{Namespace: ns, Service: svc, Repo: repo, CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

const full = "0123456789abcdef0123456789abcdef01234567"

// 镜像标注齐（source + revision）：不靠登记也认出，依据「镜像标注」；登记相同时不算冲突
func TestSources_ImageAnnotations(t *testing.T) {
	snap := svcSnap("shop", "checkout", "dev", "shop", nil, "ghcr.io/example-org/checkout:dev-0123456", digA)
	images := mapImages{digA: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/example-repo", Revision: full}}
	l, _ := newTestLocator(snap, images, reg("shop", "checkout", "Example-Org/Example-Repo"))
	got, err := l.Sources(context.Background(), "cluster-a")
	if err != nil || len(got.Data) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	r := got.Data[0]
	if r.State != model.CodeStateFound || r.Repo != "example-org/example-repo" || r.RepoBasis != "image" || r.Conflict != nil || r.Readable != model.CodeReadableOK ||
		len(r.Live.Revisions) != 1 || r.Live.Revisions[0].Revision != full || r.Live.Revisions[0].Short != "0123456" || r.Live.Revisions[0].Basis != "image" ||
		r.Registration == nil || len(r.Hints) != 0 {
		t.Errorf("镜像标注：%+v", r)
	}
	if got.Summary != (model.CodeSourceSummary{Services: 1, Found: 1}) {
		t.Errorf("汇总：%+v", got.Summary)
	}
}

// 镜像没有标注、版本是「标签@摘要」、没报 vcs.*、服务命名空间 ≠ K8s 命名空间：按落点找到 Pod，只有提交、缺仓库（partial），提示按标准怎么补
func TestSources_PartialWithoutRepo(t *testing.T) {
	conf := &apm.ServiceConformance{ResourceKeys: []string{"service.name", "service.version"}, Versions: []string{"3.5.6-abc1234@" + digB}}
	snap := svcSnap("storefront", "petshop", "dev", "petshop-run", conf, "example/petshop:3.5.6-abc1234@"+digB, digB)
	l, _ := newTestLocator(snap, mapImages{digB: {Status: imagemeta.StatusNoAnnotation}})
	r := mustOne(t, l)
	if r.State != model.CodeStatePartial || !slices.Equal(r.Missing, []string{"repo"}) || r.Readable != model.CodeReadableNoRepo ||
		len(r.Live.Revisions) != 1 || r.Live.Revisions[0].Revision != "abc1234" || r.Live.Revisions[0].Basis != "version" || r.Live.Pods != 1 {
		t.Errorf("只有提交：%+v", r)
	}
	if !slices.Equal(r.Hints, []string{model.CodeHintImageAnnotationMissing, model.CodeHintVCSAttributesMissing}) {
		t.Errorf("提示：%v", r.Hints)
	}
	d, err := l.Source(context.Background(), "cluster-a", "storefront", "petshop", envPtr("dev"))
	if err != nil || d.K8sNamespace != "petshop-run" || len(d.Pods) != 1 || d.Pods[0].K8sNamespace != "petshop-run" || d.Pods[0].ImageMeta != "no_annotation" ||
		d.Pods[0].RevisionBasis != "version" || len(d.Evidence) != 4 {
		t.Fatalf("详情：%+v %v", d, err)
	}
	ev := map[string]string{}
	for _, e := range d.Evidence {
		ev[e.Kind] = e.Status
	}
	if ev["image"] != "no_annotation" || ev["resource"] != "absent" || ev["version"] != "found" || ev["registration"] != "absent" {
		t.Errorf("证据：%v", ev)
	}
	// 登记一个不在安装范围的公开仓库后：found，依据登记
	if _, err := l.Register(context.Background(), "cluster-a", []RegistrationInput{{Namespace: "storefront", Service: "petshop", Repo: "example-org/petshop"}}); err != nil {
		t.Fatal(err)
	}
	if r := mustOne(t, l); r.State != model.CodeStateFound || r.RepoBasis != "registration" || r.Readable != model.CodeReadableOK {
		t.Errorf("登记后：%+v", r)
	}
}

// 应用自报 vcs.*：依据「资源属性」；镜像与登记都不同时用镜像的、标冲突、两边都给
func TestSources_ResourceAndConflict(t *testing.T) {
	conf := &apm.ServiceConformance{ResourceKeys: []string{"vcs.repository.url.full", "vcs.ref.head.revision"},
		VCSRepositories: []string{"https://github.com/example-org/from-resource.git"}, VCSRevisions: []string{"abcdef1"}}
	snap := svcSnap("shop", "cart", "", "shop", conf, "ghcr.io/example-org/cart:1.0", digA)
	l, _ := newTestLocator(snap, mapImages{digA: {Status: imagemeta.StatusNoAnnotation}})
	r := mustOne(t, l)
	if r.State != model.CodeStateFound || r.Repo != "example-org/from-resource" || r.RepoBasis != "resource" || r.Live.Revisions[0].Basis != "resource" {
		t.Errorf("资源属性：%+v", r)
	}
	images := mapImages{digA: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/from-image", Revision: "1111111"}}
	l, _ = newTestLocator(snap, images, reg("shop", "cart", "example-org/registered"))
	r = mustOne(t, l)
	if r.RepoBasis != "image" || r.Conflict == nil || r.Conflict.Discovered.Repo != "example-org/from-image" || r.Conflict.Discovered.Basis != "image" ||
		r.Conflict.Registered.Repo != "example-org/registered" || r.Live.Revisions[0].Revision != "1111111" {
		t.Errorf("冲突：%+v", r)
	}
	if got, _ := l.Sources(context.Background(), "cluster-a"); got.Summary.Conflicts != 1 {
		t.Errorf("汇总里的冲突数：%+v", got.Summary)
	}
}

// 旧版 Agent（体检不带值）：键在、值没有 = 不知道，结果与没报相同（⛔ 不当成「报了空值」下结论）；对照：新版带值时认出
func TestSources_OldAgentUnknown(t *testing.T) {
	old := &apm.ServiceConformance{ResourceKeys: []string{"vcs.repository.url.full", "vcs.ref.head.revision"}}
	snap := svcSnap("shop", "cart", "", "shop", old, "ghcr.io/example-org/cart:1.0", digA)
	l, _ := newTestLocator(snap, mapImages{digA: {Status: imagemeta.StatusNoAnnotation}})
	d, err := l.Source(context.Background(), "cluster-a", "shop", "cart", envPtr(""))
	if err != nil || d.Source.State != model.CodeStateNone || d.Evidence[1].Status != model.CodeEvidenceUnknown || slices.Contains(d.Source.Hints, model.CodeHintVCSAttributesMissing) {
		t.Errorf("旧版 Agent：%+v %v", d, err)
	}
}

// 滚动发布中：两个提交各几个 Pod，多的在前；没读到镜像时提示还在读
func TestSources_Rolling(t *testing.T) {
	snap := svcSnap("shop", "checkout", "dev", "shop", nil,
		"ghcr.io/example-org/checkout:dev-1111111", digA, "ghcr.io/example-org/checkout:dev-2222222", digB, "ghcr.io/example-org/checkout:dev-2222222", digB)
	l, _ := newTestLocator(snap, mapImages{})
	r := mustOne(t, l)
	if !r.Live.Rolling || len(r.Live.Revisions) != 2 || r.Live.Revisions[0].Revision != "2222222" || r.Live.Revisions[0].Pods != 2 || r.Live.Revisions[1].Pods != 1 {
		t.Errorf("滚动发布：%+v", r.Live)
	}
	if !slices.Contains(r.Hints, model.CodeHintImagePending) {
		t.Errorf("镜像还没读：%v", r.Hints)
	}
}

// 只有登记、这个集群里没见过的：也列出（seen = false），缺来源的排在前面
func TestSources_RegisteredOnlyAndOrder(t *testing.T) {
	snap := svcSnap("shop", "checkout", "dev", "shop", nil, "ghcr.io/example-org/checkout:dev-1111111", digA)
	images := mapImages{digA: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/shop", Revision: "1111111"}}
	l, _ := newTestLocator(snap, images, reg("shop", "gone", "example-org/shop"))
	got, _ := l.Sources(context.Background(), "cluster-a")
	if len(got.Data) != 2 || got.Data[0].Service != "gone" || got.Data[0].Seen || got.Data[0].State != model.CodeStatePartial ||
		got.Data[1].Service != "checkout" || !got.Data[1].Seen {
		t.Errorf("顺序与只有登记的：%+v", got.Data)
	}
	if _, err := l.Source(context.Background(), "cluster-a", "shop", "nope", envPtr("")); !errors.Is(err, ErrServiceNotFound) {
		t.Errorf("没见过也没登记：%v", err)
	}
}

// 登记：格式不对、没见过的服务整批拒绝（说第几项）；私有且不在可读名单里、与自动发现不同的照存并给警告；删一条
func TestRegister(t *testing.T) {
	snap := svcSnap("shop", "checkout", "dev", "shop", nil, "ghcr.io/example-org/checkout:dev-1111111", digA)
	images := mapImages{digA: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/shop", Revision: "1111111"}}
	l, store := newTestLocator(snap, images)
	ctx := context.Background()
	tooLongEnvironment := strings.Repeat("e", apm.MaxEnvironmentNameLen+1)
	bad := []struct {
		items []RegistrationInput
		index int
		code  string
	}{
		{[]RegistrationInput{{Namespace: "shop", Service: "checkout", Repo: "not a repo"}}, 0, RegInvalidRepo},
		{[]RegistrationInput{{Namespace: "shop", Service: "checkout", Repo: "example-org/shop"}, {Namespace: "shop", Service: "nope", Repo: "example-org/shop"}}, 1, RegServiceNotSeen},
		{[]RegistrationInput{{Namespace: "shop", Service: "checkout", Repo: "example-org/shop", Subdir: "../x"}}, 0, RegInvalidSubdir},
		{[]RegistrationInput{{Namespace: "shop\n", Service: "checkout", Repo: "example-org/shop"}}, 0, RegInvalidName},
		{[]RegistrationInput{{Namespace: "shop", Service: "checkout", Environment: &tooLongEnvironment, Repo: "example-org/shop"}}, 0, RegInvalidEnvironment},
		{[]RegistrationInput{{Namespace: "shop", Service: "checkout", Repo: "example-org/shop"}, {Namespace: "shop", Service: "checkout", Repo: "example-org/other"}}, 1, RegDuplicate},
	}
	for _, b := range bad {
		_, err := l.Register(ctx, "cluster-a", b.items)
		var inv *InvalidRegistrationError
		if !errors.As(err, &inv) || inv.Index != b.index || inv.Code != b.code {
			t.Errorf("%+v → %v", b.items, err)
		}
	}
	if len(store.rows) != 0 {
		t.Fatalf("不合格的整批不写：%+v", store.rows)
	}
	// 带点与大写的服务名可以登记（同名 Deployment 在落点里就算见过）
	res, err := l.Register(ctx, "cluster-a", []RegistrationInput{{Namespace: "shop", Service: "checkout", Repo: "example-org/private", Subdir: "svc/checkout/"}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Subdir != "svc/checkout" || res.Items[0].Environment != nil {
		t.Fatalf("登记：%+v %v", res, err)
	}
	codes := []string{}
	for _, w := range res.Warnings {
		codes = append(codes, w.Code)
	}
	if !slices.Equal(codes, []string{model.CodeWarnPrivateNotAllowed, model.CodeWarnDiffersFromDiscovered}) {
		t.Errorf("警告：%v", codes)
	}
	if err := l.Unregister(ctx, "shop", "checkout", nil); err != nil {
		t.Fatal(err)
	}
	if err := l.Unregister(ctx, "shop", "checkout", nil); !errors.Is(err, ErrRegistrationNotFound) {
		t.Errorf("再删：%v", err)
	}
}

// 代码改动用的仓库与线上提交：按服务问（K8s Service 名也认到同一个工作负载）、按工作负载问（按落点，⛔ 不拿 K8s 命名空间比服务命名空间）；
// 滚动发布中不给提交
func TestRepoFor(t *testing.T) {
	snap := svcSnap("shop", "checkout", "dev", "shop-run", nil, "ghcr.io/example-org/checkout:dev-1111111", digA)
	images := mapImages{digA: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/shop", Revision: "1111111"}}
	l, _ := newTestLocator(snap, images)
	ctx := context.Background()
	if got, _ := l.RepoForService(ctx, "cluster-a", "shop", "checkout", nil); got != (RepoChoice{Repo: "example-org/shop", Revision: "1111111", RevisionBasis: "image"}) {
		t.Errorf("按服务：%+v", got)
	}
	if got, _ := l.RepoForWorkload(ctx, "cluster-a", "shop-run/deployment/checkout"); got.Repo != "example-org/shop" {
		t.Errorf("按工作负载（落点）：%+v", got)
	}
	if got, _ := l.RepoForWorkload(ctx, "cluster-a", "shop/deployment/checkout"); got.Repo != "" {
		t.Errorf("服务命名空间里的同名工作负载不算：%+v", got)
	}
	rolling := svcSnap("shop", "checkout", "dev", "shop", nil, "ghcr.io/example-org/checkout:dev-1111111", digA, "ghcr.io/example-org/checkout:dev-2222222", digB)
	l, _ = newTestLocator(rolling, mapImages{digA: images[digA], digB: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/shop", Revision: "2222222"}})
	if got, _ := l.RepoForService(ctx, "cluster-a", "shop", "checkout", nil); got.Repo != "example-org/shop" || got.Revision != "" {
		t.Errorf("滚动发布中不给提交：%+v", got)
	}
}

func mustOne(t *testing.T, l *Locator) model.ServiceCodeSource {
	t.Helper()
	got, err := l.Sources(context.Background(), "cluster-a")
	if err != nil || len(got.Data) != 1 {
		t.Fatalf("要一行：%+v %v", got, err)
	}
	return got.Data[0]
}

type countingReadable struct{ calls int }

func (c *countingReadable) Readability(context.Context, string) string {
	c.calls++
	return model.CodeReadableOK
}

// 接入体检用的那一份不问 GitHub；页面用的那一份每个仓库问一次
func TestSourceFacts_NoGitHubCalls(t *testing.T) {
	snap := svcSnap("shop", "checkout", "dev", "shop", nil, "ghcr.io/example-org/checkout:dev-1111111", digA)
	images := mapImages{digA: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/shop", Revision: "1111111"}}
	r := &countingReadable{}
	l := NewCodeLocator(Deps{Snapshots: fakeSnaps{"cluster-a": snap}, Registrations: &memRegs{}, Images: images, Readability: r})
	facts, err := l.SourceFacts(context.Background(), "cluster-a")
	if err != nil || r.calls != 0 || facts.Data[0].Readable != model.CodeReadableUnknown || facts.Data[0].RepoBasis != "image" {
		t.Errorf("不问 GitHub：%d 次 %+v %v", r.calls, facts, err)
	}
	if got, _ := l.Sources(context.Background(), "cluster-a"); r.calls != 1 || got.Data[0].Readable != model.CodeReadableOK {
		t.Errorf("页面用的问一次：%d 次", r.calls)
	}
}

// 只有登记、最近没在链路里见过、但落点有同名工作负载在跑：后台只读见过的服务的镜像，⛔ 不说「稍后再看」，说读不到的原因；见过的服务照旧是「还没读到」
func TestSources_NotSeenImageNotWatched(t *testing.T) {
	snap := svcSnap("shop", "cart", "", "shop", nil, "ghcr.io/example-org/cart:1.0", digA)
	snap.OTel.APMServices = nil // 链路里没有这个服务，只剩工作负载与 Pod
	l, _ := newTestLocator(snap, mapImages{}, reg("shop", "cart", "example-org/registered"))
	r := mustOne(t, l)
	if r.Seen || r.Live.Pods != 1 {
		t.Fatalf("前提：没见过、有 Pod：%+v", r)
	}
	if slices.Contains(r.Hints, model.CodeHintImagePending) || !slices.Contains(r.Hints, model.CodeHintImageNotWatched) {
		t.Errorf("没见过的服务：%v", r.Hints)
	}
	// 对照：链路里见过的同一个服务，镜像还没读 = image_pending
	seen := svcSnap("shop", "cart", "", "shop", nil, "ghcr.io/example-org/cart:1.0", digA)
	l, _ = newTestLocator(seen, mapImages{}, reg("shop", "cart", "example-org/registered"))
	if r := mustOne(t, l); !r.Seen || !slices.Contains(r.Hints, model.CodeHintImagePending) || slices.Contains(r.Hints, model.CodeHintImageNotWatched) {
		t.Errorf("见过的服务：%+v", r)
	}
}
