package probes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/probe"
)

// configOptions 编辑时可选的范围（与 Agent 兜底的校验同一份常量）
func configOptions() model.ProbeConfigOptions {
	return model.ProbeConfigOptions{
		Expects:     []string{probe.Expect2xx, probe.Expect2xx3xx},
		IntervalMin: probe.MinInterval, IntervalMax: probe.MaxInterval,
		FailAfterMin: probe.MinFailAfter, FailAfterMax: probe.MaxFailAfter,
	}
}

func viewOf(t probe.Target, row *database.ProbeTarget) model.ProbeTargetView {
	v := model.ProbeTargetView{Host: t.Host, Path: t.Path, Expect: t.Expect, IntervalSeconds: t.IntervalSeconds, FailAfter: t.FailAfter}
	if row != nil {
		v.Configured, v.UpdatedBy, v.UpdatedAt = true, row.UpdatedBy, row.UpdatedAt.UTC().Format(time.RFC3339)
	}
	return v
}

// Config 见 Probes：路由里的每个域名（配置过的与没配置的）
func (s *Service) Config(ctx context.Context, clusterID string) (*model.ProbeConfigList, error) {
	stored, err := s.stored(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	hosts, err := s.domains(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	for h := range stored {
		hosts[h] = true
	}
	out := &model.ProbeConfigList{Items: []model.ProbeTargetView{}, Options: configOptions()}
	for _, h := range sortedHosts(hosts) {
		out.Items = append(out.Items, viewOf(effectiveTarget(h, stored), stored[h]))
	}
	return out, nil
}

// SetConfig 见 Probes：只能改这个集群路由里有的域名；字段都必填
func (s *Service) SetConfig(ctx context.Context, host string, in model.ProbeConfigInput, actor string) (*model.ProbeTargetView, error) {
	host = strings.ToLower(host)
	if in.ClusterID == "" || in.Path == nil || in.Expect == nil || in.IntervalSeconds == nil || in.FailAfter == nil {
		return nil, fmt.Errorf("%w：clusterId、path、expect、intervalSeconds、failAfter 都要给", ErrInvalidParams)
	}
	if !validHost(host) {
		return nil, fmt.Errorf("%w：域名不合格", ErrInvalidParams)
	}
	t := probe.Target{Host: host, Path: *in.Path, Expect: *in.Expect, IntervalSeconds: *in.IntervalSeconds, FailAfter: *in.FailAfter}
	if err := t.Validate(); err != nil {
		return nil, fmt.Errorf("%w：%w", ErrInvalidParams, err)
	}
	hosts, err := s.domains(ctx, in.ClusterID)
	if err != nil {
		return nil, err
	}
	stored, err := s.stored(ctx, in.ClusterID)
	if err != nil {
		return nil, err
	}
	if !hosts[host] && stored[host] == nil {
		return nil, model.ErrProbeHostUnknown
	}
	row := &database.ProbeTarget{ClusterID: in.ClusterID, Host: host, Path: t.Path, Expect: t.Expect,
		IntervalSeconds: t.IntervalSeconds, FailAfter: t.FailAfter, UpdatedBy: actor, UpdatedAt: s.now()}
	if err := s.repo.Upsert(ctx, row); err != nil {
		return nil, fmt.Errorf("保存探测配置: %w", err)
	}
	v := viewOf(t, row)
	return &v, nil
}

// validHost 普通域名（与 Agent 只探测的那类一致：字母、数字、连字符、点；不要通配、端口、路径）
func validHost(h string) bool {
	if h == "" || len(h) > 253 || !strings.Contains(h, ".") {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}
