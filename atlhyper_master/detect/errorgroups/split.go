package errorgroups

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
)

// 分法第 5 版：错误类型在 span 事件没有时取同一段日志记录里的。以前「异常类型为空」的那一种（拆之前那一种），
// 按日志里的异常类型分成几种；指纹的算法不变，分出来的几种是新指纹。
// 拆之前那一种的指纹 = 分出来的那一种去掉类型后的指纹（Fingerprint 与 LegacyFingerprint 各一个）：
//   - 分出来的一种第一次记进库、还没记进库时读，都从拆之前那一行接上第一次出现、已知与各回；
//   - 盯着拆之前那一种的告警条件：分出来的几种里类型来自日志的次数（TypeFromLogs）同时记在拆之前的指纹下，
//     回放时按只认 span 事件的分法查（EventTypesOnly），读数与改之前一样；
//   - 打开拆之前那一种：列出分出来的几种（库里 split_from 是它的）。

// splitKey 按日志里的异常类型分出来的一种拆之前（异常类型为空）的分组键；类型不来自日志的 ok = false
func splitKey(g *apm.ErrorGroupStat) (apm.ErrorGroupKey, bool) {
	if g.ErrorType == "" || g.TypeFromLogs <= 0 {
		return apm.ErrorGroupKey{}, false
	}
	k := g.ErrorGroupKey
	k.ErrorType = ""
	return k, true
}

// splitFromOf 记进库的 split_from：拆之前那一种的指纹；不是分出来的为空串
func splitFromOf(g *apm.ErrorGroupStat) string {
	if k, ok := splitKey(g); ok {
		return Fingerprint(k)
	}
	return ""
}

// predecessor 这一种以前可能记在哪个指纹下。legacyOnly = 只认分法加命名空间与环境之前记下的那一行（旧指纹）
type predecessor struct {
	fp         string
	legacyOnly bool
}

// predecessorsOf 按先后：自己的旧指纹那一行；分出来的再加拆之前那一种、它的旧指纹那一行
func predecessorsOf(g *apm.ErrorGroupStat) []predecessor {
	out := []predecessor{{fp: LegacyFingerprint(g.ErrorGroupKey), legacyOnly: true}}
	if k, ok := splitKey(g); ok {
		out = append(out, predecessor{fp: Fingerprint(k)}, predecessor{fp: LegacyFingerprint(k), legacyOnly: true})
	}
	return out
}

// inheritFrom 新建这一行时从哪几行继承（database.ErrorGroup.InheritFrom）
func inheritFrom(g *apm.ErrorGroupStat) []string {
	ps := predecessorsOf(g)
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.fp
	}
	return out
}

// groupRow 一种错误这一段合入库里的那一行（每分钟刷新与标为已知前补记同一个写法）
func groupRow(clusterID string, scheme int, g *apm.ErrorGroupStat) *database.ErrorGroup {
	return &database.ErrorGroup{
		ClusterID: clusterID, Fingerprint: Fingerprint(g.ErrorGroupKey), Service: g.Service, Namespace: g.Namespace,
		ErrorType: g.ErrorType, Operation: g.Operation, Peer: g.Peer, Class: g.Class, FirstSeen: g.FirstAt, LastSeen: g.LastAt, Scheme: scheme,
		StatusCode: g.StatusCode, Method: g.Method, Environment: g.Environment, LegacyFingerprint: LegacyFingerprint(g.ErrorGroupKey),
		SplitFrom: splitFromOf(g), InheritFrom: inheritFrom(g),
	}
}

// splitRows 从 fp 那一种（异常类型为空）按日志里的异常类型分出来的几种（最近出现的在前）
func (s *Service) splitRows(ctx context.Context, clusterID, fp string, limit int) ([]*database.ErrorGroup, error) {
	rows, err := s.repo.ListSplitFrom(ctx, clusterID, fp, limit)
	if err != nil {
		return nil, fmt.Errorf("读按异常类型分出来的几种: %w", err)
	}
	return rows, nil
}

// splitParent 只剩分出来的几种记在库里时（拆之前那一行已过保留期），按最近出现的那一种认出拆之前那一种：
// 类型为空、指纹是拆之前的。没有时 found = false
func (s *Service) splitParent(ctx context.Context, clusterID, fp string) (*database.ErrorGroup, bool, error) {
	rows, err := s.splitRows(ctx, clusterID, fp, 1)
	if err != nil || len(rows) == 0 {
		return nil, false, err
	}
	parent := *rows[0]
	parent.Fingerprint, parent.ErrorType, parent.SplitFrom, parent.KnownBy = fp, "", "", ""
	parent.LegacyFingerprint = LegacyFingerprint(keyOf(&parent))
	return &parent, true, nil
}
