// stored_view.go 库里记着的错误种类与回合概况，按指纹取用。

package errorgroups

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
)

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// storedView 库里的种类与回合概况（按指纹）
type storedView struct {
	groups   map[string]*database.ErrorGroup
	episodes map[string]*database.ErrorEpisodeSummary
	// watching 指纹 → 盯着它的告警条件开的、还没关闭的事件（这一回开始时还没有那起事件时，也能反查到）
	watching map[string]string
}

func (s *Service) loadStored(ctx context.Context, clusterID string) (*storedView, error) {
	groups, err := s.repo.ListGroups(ctx, clusterID, maxStoredGroups)
	if err != nil {
		return nil, fmt.Errorf("读错误种类: %w", err)
	}
	sums, err := s.repo.EpisodeSummaries(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读错误回合: %w", err)
	}
	v := &storedView{groups: map[string]*database.ErrorGroup{}, episodes: map[string]*database.ErrorEpisodeSummary{}}
	for _, g := range groups {
		v.groups[g.Fingerprint] = g
	}
	for _, e := range sums {
		v.episodes[e.Fingerprint] = e
	}
	if s.watchers != nil {
		if v.watching, err = s.watchers.WatchingIncidents(ctx, clusterID); err != nil {
			// 读不到只是少了反查，列表照给（关联的事件仍按这一回开始时记下的）
			log.Warn("读盯着错误的事件失败", "cluster", clusterID, "err", err)
		}
	}
	return v, nil
}

// rowOf 指纹 fp 的这一种在库里记的那一行与各回概况。还没按现在的指纹记进库的，读它以前记的那一行（predecessorsOf 的先后）：
// 分法加命名空间与环境之前的旧指纹那一行；按日志里的异常类型分出来的，再看拆之前那一种（异常类型为空）与它的旧指纹那一行。
// 上线后没再出现的种类，第一次出现、已知、各回与改之前一样
func (v *storedView) rowOf(g *apm.ErrorGroupStat, fp string) (*database.ErrorGroup, *database.ErrorEpisodeSummary) {
	at := v.episodeFingerprint(g, fp)
	st := v.groups[at]
	ep := v.episodes[fp]
	if ep == nil && at != fp {
		ep = v.episodes[at]
	}
	return st, ep
}

// episodeFingerprint 读哪个指纹那一行（各回也记在它下面）：库里有现在的指纹就是它；没有时按 predecessorsOf 找到的第一行。
// 回合不并：已按现在的指纹记进库的只列它自己的
func (v *storedView) episodeFingerprint(g *apm.ErrorGroupStat, fp string) string {
	if _, ok := v.groups[fp]; ok {
		return fp
	}
	for _, p := range predecessorsOf(g) {
		if old, found := v.groups[p.fp]; found && (!p.legacyOnly || isLegacyRow(old)) {
			return p.fp
		}
	}
	return fp
}
