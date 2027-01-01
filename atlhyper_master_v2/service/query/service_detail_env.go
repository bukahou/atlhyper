// atlhyper_master_v2/service/query/service_detail_env.go
// 服务详情看的是哪个环境
package query

import (
	"sort"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// servicePick 详情看的是哪个环境
type servicePick struct {
	row          *apm.APMService // 这个环境的统计；这段时间没有请求或要先选环境时为 nil
	env          string          // 看的环境（空串 = 未标环境）
	required     bool            // 没指定环境而有几个环境：先选
	environments []model.ServiceEnvironment
}

// pickServiceEnvironment 同一个（命名空间，服务名）的几行里挑详情看的那一行（规则见 GetServiceDetail）
func pickServiceEnvironment(rows []apm.APMService, ns, name string, env *string) servicePick {
	var p servicePick
	var mine []*apm.APMService
	for i := range rows {
		if rows[i].Namespace == ns && rows[i].Name == name {
			mine = append(mine, &rows[i])
		}
	}
	switch {
	case env != nil:
		p.env = *env
	case len(mine) == 1:
		p.env = mine[0].Environment
	case len(mine) > 1:
		p.required = true
	}
	names := map[string]bool{}
	for _, r := range mine {
		names[r.Environment] = true
		if !p.required && r.Environment == p.env {
			p.row = r
		}
	}
	if env != nil {
		names[*env] = true
	}
	p.environments = make([]model.ServiceEnvironment, 0, len(names))
	for n := range names {
		p.environments = append(p.environments, model.ServiceEnvironment{Name: n, Current: !p.required && n == p.env})
	}
	sort.Slice(p.environments, func(i, j int) bool {
		a, b := p.environments[i].Name, p.environments[j].Name
		if (a == "") != (b == "") {
			return b == ""
		}
		return a < b
	})
	return p
}

// detailEnv 认事件源头时按哪个环境：详情看着的那个；这段时间没有链路数据、也没指定时不知道，为 nil
func detailEnv(row model.ServiceRow, asked *string) *string {
	if row.Traced {
		return &row.Environment
	}
	return asked
}
