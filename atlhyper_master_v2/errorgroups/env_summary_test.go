package errorgroups

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// summaryFromItems 按列出来的几种重新数一遍（不筛状态时列表就是这个范围里的全部）：页面的数字格与结论那句话都只读概况，
// 概况的每一项都必须与这个范围里的几种一致
func summaryFromItems(items []model.ErrorGroupItem) (model.ErrorClassCounts, *model.ErrorClientRising, string) {
	var c model.ErrorClassCounts
	var rising *model.ErrorClientRising
	byService := map[string]int64{}
	for _, it := range items {
		countClass(&c, it)
		if it.Class == model.ErrorClassClient && it.State == model.ErrorStateRising {
			if rising == nil {
				rising = &model.ErrorClientRising{}
			}
			rising.Kinds++
			rising.Occurrences += it.Count
		}
		byService[it.Service] += it.Count
	}
	top, n := "", int64(0)
	for svc, v := range byService {
		if v > n || (v == n && svc < top) {
			top, n = svc, v
		}
	}
	return c, rising, top
}

// storedRow 以前就记下的一种（按现在的指纹）
func storedRow(k apm.ErrorGroupKey, seen time.Time) *database.ErrorGroup {
	return &database.ErrorGroup{ClusterID: "c1", Fingerprint: Fingerprint(k), Service: k.Service, Namespace: k.Namespace, Environment: k.Environment,
		ErrorType: k.ErrorType, Operation: k.Operation, FirstSeen: seen, LastSeen: seen, Scheme: apm.ErrorGroupScheme}
}

// 选一个环境时，服务端 / 调用方各几种、调用方变多的提示、出现最多的服务都只算这个环境（与种数、次数同一个范围）；
// 不选环境时与以前一样（阳性对照）
func TestList_EnvFilterAppliesToEverySummaryField(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-time.Hour), t0
	// prod：服务端新出现一种、调用方变多一种；dev：调用方又出现一种
	prodServer := apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", Environment: "prod", ErrorType: "Timeout", Operation: "POST /checkout"}
	prodClient := apm.ErrorGroupKey{Service: "gateway", Namespace: "shop", Environment: "prod", Operation: "GET /login", Class: apm.ErrorClassClient}
	devClient := apm.ErrorGroupKey{Service: "gateway", Namespace: "shop-dev", Environment: "dev", Operation: "GET /login", Class: apm.ErrorClassClient}
	agent := &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		g1 := stat(prodServer, 9, from.Add(10*time.Minute))
		g1.Buckets = []int64{0, 9}
		g2 := stat(prodClient, 40, from)
		g2.Buckets = []int64{20, 20}
		g3 := stat(devClient, 5, from)
		g3.Buckets = []int64{2, 3}
		return apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 1800, Groups: []apm.ErrorGroupStat{g1, g2, g3},
			BaselineDays: 7, Baseline: []apm.ErrorGroupBaseline{{ErrorGroupKey: prodClient, Count: 14}, {ErrorGroupKey: devClient, Count: 35}}}
	}}
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()
	// dev 那种 72 小时前见过、停了 24 小时以上 ⇒ 又出现；prod 调用方那种以前见过 ⇒ 变多
	old := t0.Add(-72 * time.Hour)
	for _, k := range []apm.ErrorGroupKey{prodClient, devClient} {
		if err := r.UpsertGroup(ctx, storedRow(k, old)); err != nil {
			t.Fatal(err)
		}
	}

	all, err := s.List(ctx, ListQuery{ClusterID: "c1", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if all.Summary.Kinds != 3 || all.Summary.ByClass.Server.Kinds != 1 || all.Summary.ByClass.Client.Kinds != 2 || all.ClientRising == nil || all.ClientRising.Kinds != 1 {
		t.Fatalf("不选环境（阳性对照）：%+v / %+v", all.Summary, all.ClientRising)
	}

	for _, env := range []string{"dev", "prod"} {
		env := env
		l, err := s.List(ctx, ListQuery{ClusterID: "c1", From: from, To: to, Env: &env})
		if err != nil {
			t.Fatal(err)
		}
		byClass, rising, top := summaryFromItems(l.Items)
		if l.Summary.ByClass != byClass {
			t.Errorf("%s：服务端 / 调用方各几种只算这个环境：%+v，按列表数是 %+v", env, l.Summary.ByClass, byClass)
		}
		if (l.ClientRising == nil) != (rising == nil) || (rising != nil && *l.ClientRising != *rising) {
			t.Errorf("%s：调用方变多的提示只算这个环境：%+v，按列表数是 %+v", env, l.ClientRising, rising)
		}
		if l.Summary.TopService != top || int64(l.Summary.Kinds) != int64(len(l.Items)) {
			t.Errorf("%s：出现最多的服务、种数：%+v", env, l.Summary)
		}
		if l.Summary.ByClass.Server.Kinds+l.Summary.ByClass.Client.Kinds != l.Summary.Kinds {
			t.Errorf("%s：两类相加等于种数：%+v", env, l.Summary)
		}
	}

	// 只看调用方时：两类的格子仍是这个环境里的两类（类别的格子不随类别筛选变），种数只算调用方
	dev := "dev"
	cl, _ := s.List(ctx, ListQuery{ClusterID: "c1", From: from, To: to, Env: &dev, Class: model.ErrorClassClient})
	if cl.Summary.Kinds != 1 || cl.Summary.ByClass.Server.Kinds != 0 || cl.Summary.ByClass.Client.Kinds != 1 || cl.ClientRising != nil {
		t.Errorf("dev 只看调用方：%+v / %+v", cl.Summary, cl.ClientRising)
	}
	// 环境的选项不受环境筛选影响
	if len(cl.Environments) != 2 {
		t.Errorf("环境的选项：%+v", cl.Environments)
	}
}
