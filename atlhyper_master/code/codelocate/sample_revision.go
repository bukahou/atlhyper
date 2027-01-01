package codelocate

import (
	"context"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/code/codelocate/live"
	"AtlHyper/atlhyper_master/code/codelocate/source"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// 版本历史的时刻有多不准：第一次看到最多晚一轮快照，最后看到隔一阵才写一次库。
// 认样例那一刻在线的是哪个版本时两头各放宽这么多（宁可认成几个同时在线、再按版本号认，也不认错）
const (
	seenSlackBefore = time.Minute
	seenSlackAfter  = live.HistoryFlushEvery + time.Minute
)

// sampleRevision 出错的样例跑的是哪个提交：
//  1. 样例的 Pod 还在 ⇒ 它跑的提交；
//  2. 不在 ⇒ 样例那一刻版本历史里在线的那个；几个同时在线（滚动发布中）时按样例的 service.version 与镜像标签认；
//  3. 都认不出 ⇒ 服务现在线上唯一的那个，how = unknown（页面写明）；现在也有几个时 rev 为空。
func (l *Locator) sampleRevision(ctx context.Context, clusterID string, sc serviceCode, sample *apm.ErrorSample) (rev, basis, how string) {
	if sample == nil {
		r, b := sc.liveRevision() // 没有样例：后面也定位不到什么，不说「认不出」
		return r, b, ""
	}
	for _, p := range sc.c.pods {
		if p.Pod == sample.Pod && sample.Pod != "" && p.Revision != "" {
			return p.Revision, p.RevisionBasis, model.CodeSampleRevPod
		}
	}
	if r, h := revisionAt(l.historySeen(ctx, clusterID, sc), sample.Timestamp, sample.Version); r.Revision != "" {
		return r.Revision, r.Basis, h
	}
	if r, b := sc.liveRevision(); r != "" {
		return r, b, model.CodeSampleRevUnknown
	}
	return "", "", ""
}

// revisionAt 某一刻在线的那一行：只有一个提交时 how = history；几个时按版本号（service.version 等于镜像标签，或它末尾的提交号对得上）
// 认出唯一一个时 how = version；认不出时 how 为空
func revisionAt(rows []seenRevision, at time.Time, version string) (seenRevision, string) {
	if at.IsZero() {
		return seenRevision{}, ""
	}
	var online []seenRevision
	for _, r := range rows {
		last := r.LastSeen
		if last.Before(r.FirstSeen) {
			last = r.FirstSeen
		}
		if at.Before(r.FirstSeen.Add(-seenSlackBefore)) || at.After(last.Add(seenSlackAfter)) {
			continue
		}
		online = append(online, r)
	}
	if r, ok := distinctRevision(online); ok {
		return r, model.CodeSampleRevHistory
	}
	if version == "" || len(online) == 0 {
		return seenRevision{}, ""
	}
	tag, _, _ := strings.Cut(strings.TrimSpace(version), "@")
	vrev := source.RevisionOfVersion(version)
	var matched []seenRevision
	for _, r := range online {
		if (r.Tag != "" && r.Tag == tag) || (vrev != "" && sameRevision(vrev, r.Revision)) {
			matched = append(matched, r)
		}
	}
	if r, ok := distinctRevision(matched); ok {
		return r, model.CodeSampleRevVersion
	}
	return seenRevision{}, ""
}

// distinctRevision 这几行都是同一个提交（同一个提交的几个摘要算一个）时给第一行；没有或不止一个时 ok = false
func distinctRevision(rows []seenRevision) (seenRevision, bool) {
	if len(rows) == 0 {
		return seenRevision{}, false
	}
	for _, r := range rows[1:] {
		if !sameRevision(rows[0].Revision, r.Revision) {
			return seenRevision{}, false
		}
	}
	return rows[0], true
}

// sameRevision 两个提交号是同一个（短的是长的前缀；不分大小写）
func sameRevision(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	return a != "" && b != "" && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a))
}
