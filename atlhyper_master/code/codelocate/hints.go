package codelocate

import (
	"slices"

	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/code/codelocate/source"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// hintsOf 「按标准怎么补」与「为什么认不出」的提示码（按固定顺序、去重）
// seen = 最近 7 天在链路里见过：后台只读见过的服务的镜像（Refresher.wantImages），没见过的还没读时说原因，⛔ 不说「稍后再看」
func hintsOf(facts []podFacts, conf *apm.ServiceConformance, merged source.RepoResult, missing []string, pods int, seen bool) []string {
	var out []string
	add := func(code string) {
		if !slices.Contains(out, code) {
			out = append(out, code)
		}
	}
	needRepo, needRev := slices.Contains(missing, source.MissingRepo), slices.Contains(missing, source.MissingRevision)
	if needRepo || needRev {
		for _, f := range facts {
			switch f.status {
			case imagemeta.StatusNoAnnotation:
				add(model.CodeHintImageAnnotationMissing)
			case imagemeta.StatusOK:
				if (needRepo && f.meta.Source == "") || (needRev && f.meta.Revision == "") {
					add(model.CodeHintImageAnnotationMissing)
				}
			}
		}
		if conf != nil && ((needRepo && !hasKey(conf, apm.ResAttrVCSRepositoryURL)) || (needRev && !hasKey(conf, apm.ResAttrVCSRevision))) {
			add(model.CodeHintVCSAttributesMissing)
		}
		for _, f := range facts {
			switch f.status {
			case imagemeta.StatusUnauthorized, imagemeta.StatusNotFound, imagemeta.StatusFailed:
				add(model.CodeHintImageNotReadable)
			case model.CodeImageMetaNotRead:
				if seen {
					add(model.CodeHintImagePending)
				} else {
					add(model.CodeHintImageNotWatched)
				}
			}
		}
	}
	for _, f := range facts {
		if f.img.Container == "" {
			add(model.CodeHintContainerAmbiguous)
		}
	}
	if merged.Basis != "" && !merged.Repo.Supported() {
		add(model.CodeHintRepoNotSupported)
	}
	if len(merged.Ambiguous) > 0 {
		add(model.CodeHintSourceAmbiguous)
	}
	if pods == 0 {
		add(model.CodeHintNoPods)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

// evidenceOf 四条发现路各给了什么（详情用）
func evidenceOf(facts []podFacts, conf *apm.ServiceConformance, pods []model.CodeSourcePod, imageRepos, resRepos []source.Repo, reg *source.Repo, merged source.RepoResult) []model.CodeSourceEvidence {
	img := model.CodeSourceEvidence{Kind: source.BasisImage, Repos: urlsOf(imageRepos), Revisions: []string{}}
	statuses := map[string]bool{}
	for _, f := range facts {
		statuses[f.status] = true
		if r := source.CleanRevision(f.meta.Revision); r != "" && !slices.Contains(img.Revisions, r) {
			img.Revisions = append(img.Revisions, r)
		}
	}
	switch {
	case slices.Contains(merged.Ambiguous, source.BasisImage):
		img.Status = model.CodeEvidenceAmbiguous
	case len(img.Repos) > 0 || len(img.Revisions) > 0:
		img.Status = model.CodeEvidenceFound
	case statuses[imagemeta.StatusUnauthorized] || statuses[imagemeta.StatusNotFound] || statuses[imagemeta.StatusFailed]:
		img.Status = model.CodeEvidenceNotReadable
	case statuses[model.CodeImageMetaNotRead] || len(facts) == 0:
		img.Status = model.CodeEvidenceUnknown
	default:
		img.Status = model.CodeEvidenceNoAnnotation
	}

	res := model.CodeSourceEvidence{Kind: source.BasisResource, Repos: urlsOf(resRepos), Revisions: []string{}}
	switch {
	case conf == nil:
		res.Status = model.CodeEvidenceUnknown
	default:
		for _, v := range conf.VCSRevisions {
			if r := source.CleanRevision(v); r != "" {
				res.Revisions = append(res.Revisions, r)
			}
		}
		switch {
		case slices.Contains(merged.Ambiguous, source.BasisResource):
			res.Status = model.CodeEvidenceAmbiguous
		case len(res.Repos) > 0 || len(res.Revisions) > 0:
			res.Status = model.CodeEvidenceFound
		case hasKey(conf, apm.ResAttrVCSRepositoryURL) || hasKey(conf, apm.ResAttrVCSRevision):
			res.Status = model.CodeEvidenceUnknown // 报了键、没带值：旧版 Agent
		default:
			res.Status = model.CodeEvidenceAbsent
		}
	}

	ver := model.CodeSourceEvidence{Kind: source.BasisVersion, Status: model.CodeEvidenceAbsent, Repos: []string{}, Revisions: []string{}}
	for _, p := range pods {
		if r := source.RevisionOfImageRef(p.Image); r != "" && !slices.Contains(ver.Revisions, r) {
			ver.Revisions = append(ver.Revisions, r)
		}
	}
	if conf != nil {
		for _, v := range conf.Versions {
			if r := source.RevisionOfVersion(v); r != "" && !slices.Contains(ver.Revisions, r) {
				ver.Revisions = append(ver.Revisions, r)
			}
		}
	}
	if len(ver.Revisions) > 0 {
		ver.Status = model.CodeEvidenceFound
	}

	regEv := model.CodeSourceEvidence{Kind: source.BasisRegistration, Status: model.CodeEvidenceAbsent, Repos: []string{}, Revisions: []string{}}
	if reg != nil {
		regEv.Status, regEv.Repos = model.CodeEvidenceFound, []string{reg.URL}
	}
	return []model.CodeSourceEvidence{img, res, ver, regEv}
}

// urlsOf 仓库地址（规范化后的，去重）
func urlsOf(repos []source.Repo) []string {
	out := []string{}
	for _, r := range repos {
		if !slices.Contains(out, r.URL) {
			out = append(out, r.URL)
		}
	}
	return out
}
