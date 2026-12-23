package command

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/command"
)

// handleQueryProbes 处理外部探测查询指令：只按本 Agent 的集群取（页面按集群看）
func (s *commandService) handleQueryProbes(ctx context.Context, cmd *command.Command) (any, error) {
	if s.probeQueryRepo == nil {
		return nil, errClickHouseNotConfigured
	}
	var p command.QueryProbesParams
	if err := parseQuery(cmd, &p); err != nil {
		return nil, err
	}
	switch p.Action() {
	case command.ProbesLatest:
		return s.probeQueryRepo.Latest(ctx, s.clusterID, p.SinceOr(15*time.Minute), p.Attempts)
	case command.ProbesBars:
		return s.probeQueryRepo.Buckets(ctx, s.clusterID, p.Host, probeRange(p, 24*time.Hour), time.Duration(p.BucketSeconds)*time.Second, false)
	case command.ProbesSeries:
		return s.probeQueryRepo.Buckets(ctx, s.clusterID, p.Host, probeRange(p, 6*time.Hour), time.Duration(p.BucketSeconds)*time.Second, true)
	case command.ProbesLastFailure:
		return s.probeQueryRepo.LastFailure(ctx, s.clusterID, p.Host, probeRange(p, 6*time.Hour), p.Expect)
	case command.ProbesFirstOpened:
		return s.probeQueryRepo.FirstOpened(ctx, s.clusterID, probeRange(p, 24*time.Hour))
	}
	return nil, fmt.Errorf("unknown probes sub_action: %s", p.SubAction) // Validate 已拦下，走不到
}

// probeRange 探测按哪段取：给了起止按起止（Validate 已核对成对、格式），否则最近 since（没给时 def）
func probeRange(p command.QueryProbesParams, def time.Duration) repository.ProbeRange {
	if p.StartTime != "" {
		from, _ := time.Parse(time.RFC3339Nano, p.StartTime)
		to, _ := time.Parse(time.RFC3339Nano, p.EndTime)
		return repository.ProbeRange{From: from, To: to}
	}
	return repository.ProbeRange{Since: p.SinceOr(def)}
}
