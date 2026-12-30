package query

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 正式这一组：写了 production、prod 的，加上没写环境、命名空间结尾也看不出是别的环境的（没有它，没写环境的服务会从「正式」里消失）
func TestEnvGroupCond(t *testing.T) {
	env, ns := envExpr(""), serviceNamespaceExpr("")
	for _, c := range []struct{ group, want, last string }{
		{"production", "(lower(" + env + ") IN (?, ?, ?, ?) OR (" + env + " = '' AND NOT match(lower(" + ns + "), ?)))", "dev"},
		{"next", "(lower(" + env + ") IN (?) OR (" + env + " = '' AND match(lower(" + ns + "), ?)))", "next"},
		{"jp-blue", "lower(" + env + ") IN (?)", "jp-blue"},
	} {
		cond, args := envGroupCond(c.group)
		if cond != c.want {
			t.Errorf("%s：%s\nwant %s", c.group, cond, c.want)
		}
		if last, _ := args[len(args)-1].(string); strings.Count(cond, "?") != len(args) || args[0] != c.group || !strings.Contains(last, c.last) {
			t.Errorf("%s 的参数 %v", c.group, args)
		}
	}
}

// 链路清单（选没选服务都算）、有问题的链路、日志都按组筛
func TestQueries_FilterByEnvGroup(t *testing.T) {
	ctx := context.Background()
	want, _ := envGroupCond("dev")
	scope := apm.ServiceScope{EnvGroup: "dev"}
	for name, call := range map[string]func(r *traceRepository){
		"全部服务的链路": func(r *traceRepository) {
			_, _ = r.ListTraces(ctx, "", scope, "", 0, 50, time.Hour, "", "", "", "", "")
		},
		"一个服务的链路": func(r *traceRepository) {
			_, _ = r.ListTraces(ctx, "checkout", scope, "", 0, 50, time.Hour, "", "", "", "", "")
		},
		"有问题的链路": func(r *traceRepository) {
			_, _ = r.ListProblemTraces(ctx, command.QueryTracesParams{EnvGroup: "dev", TraceProblemParams: command.TraceProblemParams{Problem: command.TraceProblemFailed}}, 50, time.Hour)
		},
	} {
		c := newSQLCapture(t)
		call(&traceRepository{client: c})
		if len(c.queries) != 1 || strings.Count(c.queries[0], want) != 1 {
			t.Errorf("%s 没按组筛：%v", name, c.queries)
		}
	}
	where, args, err := (&logRepository{}).buildWhere(300, repository.LogQueryOptions{EnvGroup: "dev"})
	if err != nil || !strings.Contains(where, want) || len(args) != 4 {
		t.Errorf("日志没按组筛：%s %v %v", where, args, err)
	}
}
