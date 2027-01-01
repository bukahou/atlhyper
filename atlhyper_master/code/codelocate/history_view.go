package codelocate

import (
	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/code/codelocate/source"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// historyOf 版本历史的各行认出提交：镜像标注 > 标签末尾的提交号（服务级的资源属性说不清是哪一段时间的，不用）
func (l *Locator) historyOf(rows []database.WorkloadRevision, p imagemeta.Platform) []model.CodeRevisionHistory {
	out := make([]model.CodeRevisionHistory, 0, len(rows))
	for _, r := range rows {
		h := model.CodeRevisionHistory{Container: r.Container, Digest: r.Digest, Image: r.ImageRef,
			FirstSeen: database.Stamp(r.FirstSeen), LastSeen: database.Stamp(r.LastSeen)}
		h.Revision, h.RevisionBasis = l.revisionOfHistoryRow(r, p)
		out = append(out, h)
	}
	return out
}

// revisionOfHistoryRow 版本历史的一行跑的是哪个提交
func (l *Locator) revisionOfHistoryRow(r database.WorkloadRevision, p imagemeta.Platform) (revision, basis string) {
	in := source.RevisionInputs{ImageTag: source.RevisionOfImageRef(r.ImageRef)}
	if l.d.Images != nil {
		if m, ok := l.d.Images.Lookup(r.Digest, p); ok {
			in.Image = m.Revision
		}
	}
	return source.PodRevision(in)
}
