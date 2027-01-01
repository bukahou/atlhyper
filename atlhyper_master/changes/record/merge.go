package record

import (
	"encoding/json"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// MergeWithin 同一个对象的几次发布隔多久以内算同一次（一次同步常在几十秒内出两个版本）
const MergeWithin = time.Minute

// MergeRollouts 同一个对象在 MergeWithin 之内的几次发布合成一行：取先到的那一条的时刻与编号，改动的项合起来（mergeDetail）
func MergeRollouts(items []model.ChangeItem) []model.ChangeItem {
	sorted := append([]model.ChangeItem(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At < sorted[j].At })
	out := make([]model.ChangeItem, 0, len(sorted))
	last := map[string]int{} // 对象键 → out 里它最近一次发布的下标
	for _, it := range sorted {
		if it.Kind == KindRollout {
			if i, ok := last[it.Entity.Key]; ok {
				prev, _ := time.Parse(time.RFC3339, out[i].At)
				at, _ := time.Parse(time.RFC3339, it.At)
				if at.Sub(prev) <= MergeWithin {
					out[i].Detail = mergeDetail(out[i].Detail, it.Detail)
					SetVersions(&out[i])
					continue
				}
			}
			last[it.Entity.Key] = len(out)
		}
		out = append(out, it)
	}
	return out
}

// mergeDetail 两次发布的改动合起来：同名的开关取「或」；名单（一列名字：改到的 sidecar、改了哪几类）
// 重复的只留一个、按名字排；别的列表（镜像的前后）接起来；其余取先到的
func mergeDetail(a, b json.RawMessage) json.RawMessage {
	var ma, mb map[string]json.RawMessage
	if json.Unmarshal(a, &ma) != nil || json.Unmarshal(b, &mb) != nil {
		return a
	}
	if ma == nil {
		ma = map[string]json.RawMessage{}
	}
	for k, vb := range mb {
		va, ok := ma[k]
		if !ok {
			ma[k] = vb
			continue
		}
		if names, ok := mergedNames(va, vb); ok {
			ma[k] = names
			continue
		}
		var ba, bb bool
		var la, lb []json.RawMessage
		switch {
		case json.Unmarshal(va, &ba) == nil && json.Unmarshal(vb, &bb) == nil:
			ma[k], _ = json.Marshal(ba || bb)
		case json.Unmarshal(va, &la) == nil && json.Unmarshal(vb, &lb) == nil:
			ma[k], _ = json.Marshal(append(la, lb...))
		}
	}
	out, err := json.Marshal(ma)
	if err != nil {
		return a
	}
	return out
}

// mergedNames 两份名单合成一份：重复的只留一个，按名字排；有一份不是名单、或两份都是空的时不合
func mergedNames(a, b json.RawMessage) (json.RawMessage, bool) {
	var la, lb []string
	if json.Unmarshal(a, &la) != nil || json.Unmarshal(b, &lb) != nil || len(la)+len(lb) == 0 {
		return nil, false
	}
	out, err := json.Marshal(slices.Compact(slices.Sorted(slices.Values(append(la, lb...)))))
	return out, err == nil
}
