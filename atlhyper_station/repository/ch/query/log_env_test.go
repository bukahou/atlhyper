package query

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
	"AtlHyper/model/log"
)

// 日志按环境筛：给了环境时加一个条件（与链路同一个取法），给空串 = 只要没报环境的；不给时与以前逐字相同
func TestBuildWhere_Env(t *testing.T) {
	r := &logRepository{}
	plain, plainArgs, err := r.buildWhere(300, repository.LogQueryOptions{Service: "checkout"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, "deployment.environment") || len(plainArgs) != 1 {
		t.Errorf("不给环境：与以前一样：%s %v", plain, plainArgs)
	}
	dev := "dev"
	where, args, err := r.buildWhere(300, repository.LogQueryOptions{Service: "checkout", Env: &dev})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(where, sqlpart.EnvExpr("")+" = ?") || !strings.Contains(where, "Timestamp >= now() - INTERVAL 300 SECOND") || len(args) != 2 || args[1] != "dev" {
		t.Errorf("给了环境：%s %v", where, args)
	}
	none := ""
	_, args, _ = r.buildWhere(300, repository.LogQueryOptions{Env: &none})
	if len(args) != 1 || args[0] != "" {
		t.Errorf("给空串：只要没报环境的：%v", args)
	}
}

// 柱图旁的命名空间分布与环境的选项出自同一条查询（按命名空间 × 环境分组，查询条数不变），带时间窗与上限
func TestHistogramFacetsQueries_NamespaceEnvPairs(t *testing.T) {
	r := &logRepository{}
	where, _, _ := r.buildWhere(3600, repository.LogQueryOptions{})
	_, ns := histogramFacetsQueries(where)
	for _, want := range []string{sqlpart.ServiceNamespaceExpr("") + " AS ns", sqlpart.EnvExpr("") + " AS env", "GROUP BY ns, env", "Timestamp >= now() - INTERVAL 3600 SECOND", "LIMIT "} {
		if !strings.Contains(ns, want) {
			t.Errorf("缺 %q：\n%s", want, ns)
		}
	}
}

// 命名空间 × 环境的行合成命名空间的分布（从多到少，最多 20 个）与环境的选项（从多到少）；
// 没报环境的日志在环境里是空串一项
func TestFoldNamespaceEnvRows(t *testing.T) {
	rows := []log.NamespaceEnvCount{{Namespace: "shop", Environment: "prod", Count: 50}, {Namespace: "shop-dev", Environment: "dev", Count: 30}, {Namespace: "shop", Environment: "", Count: 5}, {Namespace: "jobs", Environment: "prod", Count: 5}}
	nss, envs := log.FoldNamespaceEnvRows(rows)
	if want := []log.NamespaceCount{{Namespace: "shop", Count: 55}, {Namespace: "shop-dev", Count: 30}, {Namespace: "jobs", Count: 5}}; !reflect.DeepEqual(nss, want) {
		t.Errorf("命名空间：%+v", nss)
	}
	if want := []log.EnvironmentCount{{Environment: "prod", Count: 55}, {Environment: "dev", Count: 30}, {Environment: "", Count: 5}}; !reflect.DeepEqual(envs, want) {
		t.Errorf("环境：%+v", envs)
	}
	nss, envs = log.FoldNamespaceEnvRows(nil)
	if nss == nil || envs == nil || len(nss)+len(envs) != 0 {
		t.Errorf("没有行：空列表（⛔ nil）：%v %v", nss, envs)
	}
}

// 柱图的结果带上环境的选项（读取与组装用 SQLite 造出的结果行）
func TestQueryHistogramFacets_Environments(t *testing.T) {
	db := querytest.SqliteDB(t)
	r := &logRepository{}
	where, _, _ := r.buildWhere(900, repository.LogQueryOptions{})
	svcQ, nsQ := histogramFacetsQueries(where)
	client := &querytest.CannedClient{Db: db, Canned: map[string]string{
		svcQ: `SELECT 'checkout', 'prod', 80 UNION ALL SELECT 'checkout', 'dev', 20`,
		nsQ:  `SELECT 'shop', 'prod', 50 UNION ALL SELECT 'shop-dev', 'dev', 30`,
	}}
	repo := &logRepository{client: client}
	svcs, nss, envs, err := repo.queryHistogramFacets(context.Background(), where, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(svcs) != 2 || len(nss) != 2 || len(envs) != 2 || envs[0].Environment != "prod" {
		t.Errorf("服务 %+v 命名空间 %+v 环境 %+v", svcs, nss, envs)
	}
	if want := []log.ServiceEnvCount{{Service: "checkout", Environment: "prod", Count: 80}, {Service: "checkout", Environment: "dev", Count: 20}}; !reflect.DeepEqual(svcs, want) {
		t.Errorf("同名服务两个环境分成两行：%+v", svcs)
	}
}

// 服务分布按（服务，环境）分组：与柱图同一个 WHERE，带时间窗与上限（查询条数不变，只多一个分组列）
func TestHistogramFacetsQueries_ServiceEnvPairs(t *testing.T) {
	r := &logRepository{}
	where, _, _ := r.buildWhere(86400, repository.LogQueryOptions{})
	svc, _ := histogramFacetsQueries(where)
	for _, want := range []string{"SELECT ServiceName, " + sqlpart.EnvExpr("") + " AS env, count() AS cnt", "GROUP BY ServiceName, env", "Timestamp >= now() - INTERVAL 86400 SECOND", fmt.Sprintf("LIMIT %d", log.MaxHistogramServices)} {
		if !strings.Contains(svc, want) {
			t.Errorf("缺 %q：\n%s", want, svc)
		}
	}
}

// 日志按一组环境筛：与链路清单同一个条件
func TestBuildWhere_EnvGroup(t *testing.T) {
	conds, _ := sqlpart.ScopeConds(apm.ServiceScope{EnvGroup: "dev"})
	where, args, err := (&logRepository{}).buildWhere(300, repository.LogQueryOptions{EnvGroup: "dev"})
	if err != nil || !strings.Contains(where, conds[0]) || len(args) != 4 {
		t.Errorf("日志没按组筛：%s %v %v", where, args, err)
	}
}
