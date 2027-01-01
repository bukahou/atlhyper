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

// inside.go 探测是从集群里面打自己的域名。很多路由器不支持从里面绕回来：里面连不上，外面访问一切正常，从这里分不出来。
//
//   - 从里面从来没有过回应、又连不上的：不算打不开、不开事件，请人用手机流量打开试一次。
//   - 试过打得开的记一次（谁、什么时候），以后连不上不再报；从里面又打得开过一次，这次确认就作废，之后照常判。
//   - 以前从里面有过回应（哪怕是 404）、现在连不上的，照旧算打不开。

// confirmedOutside 这个集群里确认过的；读不到时当没有（记一条告警）
func (s *Service) confirmedOutside(ctx context.Context, clusterID string) map[string]*database.ProbeOutside {
	if s.outside == nil {
		return nil
	}
	rows, err := s.outside.List(ctx, clusterID)
	if err != nil {
		log.Warn("读「从外面打得开」的确认失败，当没有确认过", "cluster", clusterID, "err", err)
	}
	return rows
}

// connectFailing 最近一次就是没连上的域名
func connectFailing(latest map[string]*probe.HostLatest) map[string]bool {
	out := map[string]bool{}
	for host, l := range latest {
		if l != nil && len(l.Attempts) > 0 && connectFailed(l.Attempts[0].ErrorType) {
			out[host] = true
		}
	}
	return out
}

// dropOutdatedOutside 确认之后从里面又打得开过的，删掉那次确认：现在从里面看得见它了，再打不开就是真的坏了
func (s *Service) dropOutdatedOutside(ctx context.Context, clusterID string, rules ruleSet, latest map[string]*probe.HostLatest) {
	for host, row := range rules.outside {
		l := latest[host]
		if l == nil || len(l.Attempts) == 0 {
			continue
		}
		at, err := time.Parse(time.RFC3339, l.Attempts[0].At)
		if err != nil || !at.After(row.ConfirmedAt) || rules.of(host).outcomeOf(l.Attempts[0]) != outcomeOpened {
			continue
		}
		if err := s.outside.Delete(ctx, clusterID, host); err != nil {
			log.Warn("删掉过时的「从外面打得开」失败，下一轮再试", "cluster", clusterID, "host", host, "err", err)
		}
	}
}

// ConfirmOutside 见 Probes
func (s *Service) ConfirmOutside(ctx context.Context, clusterID, host string, reachable bool, actor string) error {
	host = strings.ToLower(host)
	if clusterID == "" || !validHost(host) || s.outside == nil {
		return fmt.Errorf("%w：clusterId 与域名都要给，域名要合格", ErrInvalidParams)
	}
	hosts, err := s.domains(ctx, clusterID)
	if err != nil {
		return err
	}
	if !hosts[host] {
		return model.ErrProbeHostUnknown
	}
	if !reachable {
		return s.outside.Delete(ctx, clusterID, host)
	}
	return s.outside.Save(ctx, &database.ProbeOutside{ClusterID: clusterID, Host: host, ConfirmedBy: actor, ConfirmedAt: s.now().UTC()})
}
