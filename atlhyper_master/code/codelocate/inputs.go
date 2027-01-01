package codelocate

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/code/codelocate/source"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// inputs 一次查询要用的：快照、登记、要列的服务
type inputs struct {
	clusterID string
	snap      *cluster.ClusterSnapshot
	regs      []source.Registration
	rows      []database.CodeRegistration
	ids       []ServiceID
	listed    map[ServiceID]bool
	seen      map[ServiceID]bool
}

func (l *Locator) inputs(ctx context.Context, clusterID string) (*inputs, error) {
	snap, err := l.d.Snapshots.GetSnapshot(clusterID)
	if err != nil {
		snap = nil // 没有快照：只列登记
	}
	rows, err := l.d.Registrations.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("读代码来源的登记: %w", err)
	}
	in := &inputs{clusterID: clusterID, snap: snap, rows: rows, listed: map[ServiceID]bool{}, seen: map[ServiceID]bool{}}
	for _, r := range rows {
		in.regs = append(in.regs, registrationOf(r))
	}
	for _, id := range SeenServices(snap) {
		in.seen[id] = true
		in.listed[id] = true
		in.ids = append(in.ids, id)
	}
	// 只有登记、这个集群里没见过的：登记带环境时按那个环境列一行，各环境都算的、这个服务名一个环境都没见过时列一行（环境空串）
	for _, r := range in.regs {
		if r.Env != nil {
			id := ServiceID{r.Namespace, r.Service, *r.Env}
			if !in.listed[id] {
				in.listed[id] = true
				in.ids = append(in.ids, id)
			}
			continue
		}
		if !in.anySeen(r.Namespace, r.Service) {
			id := ServiceID{r.Namespace, r.Service, ""}
			if !in.listed[id] {
				in.listed[id] = true
				in.ids = append(in.ids, id)
			}
		}
	}
	return in, nil
}

// anySeen 这个（命名空间，服务名）在哪个环境见过
func (in *inputs) anySeen(namespace, name string) bool {
	for id := range in.seen {
		if id.Namespace == namespace && id.Name == name {
			return true
		}
	}
	return false
}

func registrationOf(r database.CodeRegistration) source.Registration {
	return source.Registration{Namespace: r.Namespace, Service: r.Service, Env: r.Env, Repo: r.Repo, Subdir: r.Subdir}
}

// registrationRow 这个服务用的那条登记（库里的一行，带时刻）
func (in *inputs) registrationRow(reg *source.Registration) *database.CodeRegistration {
	if reg == nil {
		return nil
	}
	for i := range in.rows {
		r := &in.rows[i]
		if r.Namespace == reg.Namespace && r.Service == reg.Service && sameEnv(r.Env, reg.Env) {
			return r
		}
	}
	return nil
}

func sameEnv(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
