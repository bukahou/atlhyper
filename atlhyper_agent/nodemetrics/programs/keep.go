package programs

import (
	"slices"
	"strings"
	"time"

	"AtlHyper/model_v3/metrics"
)

const (
	topPrograms = 8                // 每一样送用得最多的几个
	maxPrograms = 16               // 连同留着的最多几个
	keptFor     = 10 * time.Minute // 进过前几名之后留多久：在线上来回的，曲线不会断断续续
)

// Row 一个程序用了多少
type Row struct {
	Key   metrics.ProgramKey
	Kind  metrics.ProgramKind
	Value float64
}

// keeper 一样东西（CPU、内存、读、写）最近进过前几名的
type keeper struct {
	until map[metrics.ProgramKey]time.Time
}

// pick 送哪几个：现在的前几名，与最近进过前几名的；用得不到 floor 的不送。所有的 Pod 合起来那一行另算，不占名额
func (k *keeper) pick(rows []Row, floor float64, at time.Time) []Row {
	if k.until == nil {
		k.until = map[metrics.ProgramKey]time.Time{}
	}
	rows = slices.DeleteFunc(rows, func(r Row) bool { return r.Value < floor })
	slices.SortFunc(rows, func(a, b Row) int {
		switch {
		case a.Key.Pods != b.Key.Pods:
			if a.Key.Pods {
				return -1
			}
			return 1
		case a.Value != b.Value:
			if a.Value > b.Value {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Key.Unit+a.Key.Program+a.Key.Container, b.Key.Unit+b.Key.Program+b.Key.Container)
	})
	var out []Row
	place := 0
	for _, row := range rows {
		if row.Key.Pods {
			out = append(out, row)
			continue
		}
		if place++; place <= topPrograms {
			k.until[row.Key] = at.Add(keptFor)
		}
		if at.Before(k.until[row.Key]) && place <= maxPrograms {
			out = append(out, row)
		}
	}
	for key, until := range k.until {
		if !at.Before(until) {
			delete(k.until, key)
		}
	}
	return out
}
