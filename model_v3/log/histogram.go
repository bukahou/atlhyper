// histogram.go 日志柱图的格宽，与由（时间，级别）、（服务，命名空间，环境）的条数折出柱子与分布：
// Agent 现查与主控按整点合出来的用同一套。

package log

import (
	"cmp"
	"slices"
	"strings"
)

// 柱图旁边的分布最多带几个（服务，环境）、几个命名空间；命名空间 × 环境最多取几行（命名空间与环境的选项都从这些行合成）
const (
	MaxHistogramServices   = 10
	MaxHistogramNamespaces = 20
	MaxHistogramNsEnvRows  = 100
)

// longHistogramSteps 半天以上的范围的格宽（秒）：取整的小时，几段时间的计数才能逐格相加
var longHistogramSteps = []int64{3600, 7200, 10800, 21600, 43200, 86400}

// HistogramStep 柱图的格宽（秒）：约 30 格，最窄 10 秒；半天以上的取整到小时
func HistogramStep(sec int64) int64 {
	if sec < 12*3600 {
		return max(10, sec/30)
	}
	for _, step := range longHistogramSteps {
		if step*30 >= sec {
			return step
		}
	}
	return longHistogramSteps[len(longHistogramSteps)-1]
}

// NamespaceEnvCount 命名空间 × 环境的一行
type NamespaceEnvCount struct {
	Namespace, Environment string
	Count                  int64
}

// FoldNamespaceEnvRows 命名空间 × 环境的行合成命名空间的分布（最多 MaxHistogramNamespaces 个）与环境的选项，都从多到少、同数按名字
func FoldNamespaceEnvRows(rows []NamespaceEnvCount) ([]NamespaceCount, []EnvironmentCount) {
	byNs, byEnv := map[string]int64{}, map[string]int64{}
	for _, r := range rows {
		byNs[r.Namespace] += r.Count
		byEnv[r.Environment] += r.Count
	}
	namespaces := make([]NamespaceCount, 0, len(byNs))
	for ns, n := range byNs {
		namespaces = append(namespaces, NamespaceCount{Namespace: ns, Count: n})
	}
	slices.SortFunc(namespaces, func(a, b NamespaceCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Namespace, b.Namespace))
	})
	envs := make([]EnvironmentCount, 0, len(byEnv))
	for env, n := range byEnv {
		envs = append(envs, EnvironmentCount{Environment: env, Count: n})
	}
	slices.SortFunc(envs, func(a, b EnvironmentCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(b.Environment, a.Environment)) // 同数时有名字的在前，未标环境（空串）排后
	})
	return namespaces[:min(len(namespaces), MaxHistogramNamespaces)], envs
}

// HistogramPoints 把（时间, 级别, 条数）的桶按时间合成一点一行，并算出总数与各级别条数
func HistogramPoints(buckets []HistogramBucket) ([]HistogramPoint, int64, LevelCounts) {
	points := []HistogramPoint{}
	index := map[int64]int{}
	var total int64
	var levels LevelCounts
	for _, b := range buckets {
		key := b.Timestamp.UnixMilli()
		i, ok := index[key]
		if !ok {
			i = len(points)
			index[key] = i
			points = append(points, HistogramPoint{Timestamp: b.Timestamp})
		}
		points[i].Add(b.Severity, b.Count)
		levels.Add(b.Severity, b.Count)
		total += b.Count
	}
	slices.SortFunc(points, func(a, b HistogramPoint) int { return a.Timestamp.Compare(b.Timestamp) })
	return points, total, levels
}
