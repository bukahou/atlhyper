package conformance

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// 代码来源一项：应用自己按标准说清了仓库与线上提交（镜像的 OCI 标注，或 OTel 的 vcs.* 资源属性）才算有。
// 镜像标注不在链路数据里，取自代码来源（codelocate 按镜像摘要读到的）；没有代码来源时只按资源属性判。
const (
	codeSourceKey = "code_source"
	// OCI 镜像标注的名字（image-spec annotations）
	ociSourceName   = "org.opencontainers.image.source"
	ociRevisionName = "org.opencontainers.image.revision"

	statePartial    = "partial"
	stateRegistered = "registered"
)

// 依据里算「应用自报」的两种（code/codelocate/source 的 BasisImage、BasisResource）
var appBases = []string{"image", "resource"}

// judgeCodeSource 代码来源：仓库与线上提交都由应用按标准报了 = present；只靠登记认出仓库 = registered；报了一样 = partial；都没有 = missing
func judgeCodeSource(res keySet, code *model.ServiceCodeSource) model.ConformanceItem {
	b := newItem(codeSourceKey, groupResource)
	_, repoSeen := res.attrGrade(asSpanAttr(apm.ResAttrVCSRepositoryURL))
	_, revSeen := res.attrGrade(asSpanAttr(apm.ResAttrVCSRevision))
	b.item.Seen = append(b.item.Seen, repoSeen...)
	b.item.Seen = append(b.item.Seen, revSeen...)
	repoApp, revApp, registered := len(repoSeen) > 0, len(revSeen) > 0, false
	if code != nil {
		switch code.RepoBasis {
		case "image":
			repoApp = true
			b.item.Seen = append(b.item.Seen, ociSourceName)
		case "resource":
			repoApp = true
		case "registration":
			registered = true
		}
		fromVersion := false
		for _, r := range code.Live.Revisions {
			if slices.Contains(appBases, r.Basis) {
				revApp = true
				if r.Basis == "image" {
					b.item.Seen = append(b.item.Seen, ociRevisionName)
				}
			} else if r.Basis == "version" {
				fromVersion = true
			}
		}
		if fromVersion && !revApp {
			b.note("revision_from_version", model.ConformanceBasisAtlHyper, nil)
		}
	}
	if !repoApp {
		b.item.Wanted = append(b.item.Wanted, ociSourceName, apm.ResAttrVCSRepositoryURL.Name)
	}
	if !revApp {
		b.item.Wanted = append(b.item.Wanted, ociRevisionName, apm.ResAttrVCSRevision.Name)
	}
	switch {
	case repoApp && revApp:
		b.item.State = statePresent
	case registered:
		b.item.State, b.item.Grade = stateRegistered, model.ConformanceGradeMissing
		b.note("code_registered", model.ConformanceBasisAtlHyper, nil)
	case repoApp || revApp:
		b.item.State, b.item.Grade = statePartial, model.ConformanceGradeMissing
	default:
		b.item.State, b.item.Grade = stateMissing, model.ConformanceGradeMissing
	}
	if b.item.Grade == model.ConformanceGradeMissing {
		b.item.Affects = append(b.item.Affects, "code_locate")
	}
	return b.done()
}
