package codelocate

import (
	"slices"
	"sort"

	"AtlHyper/atlhyper_master_v2/codelocate/imagemeta"
	"AtlHyper/atlhyper_master_v2/codelocate/live"
	"AtlHyper/atlhyper_master_v2/codelocate/source"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/apm"
)

// computed 一个服务算出来的：一览那一行、详情多的几样
type computed struct {
	view     model.ServiceCodeSource
	target   serviceresolve.ServiceTarget
	pods     []model.CodeSourcePod
	evidence []model.CodeSourceEvidence
	platform imagemeta.Platform // 第一个 Pod 所在节点的平台（版本历史认提交用）
}

// podFacts 一个 Pod 的镜像标注读得怎样
type podFacts struct {
	img    live.PodImage
	meta   imagemeta.Meta
	status string // imagemeta.Status* / model.CodeImageMeta*
}

func (l *Locator) hasSource(_ string, digest string, p imagemeta.Platform) bool {
	if l.d.Images == nil {
		return false
	}
	m, ok := l.d.Images.Lookup(digest, p)
	return ok && m.Source != ""
}

// compute 一个服务的代码来源（规则见 source 包；这里只收集各来源、按 Pod 认提交、出提示）
func (l *Locator) compute(in *inputs, id ServiceID) computed {
	conf := conformanceOf(in.snap, id)
	target, imgs := live.ServicePods(in.snap, id.Namespace, id.Name, id.Environment, containersOf(conf), l.hasSource)
	facts := make([]podFacts, len(imgs))
	var imageRepos []source.Repo
	for i, img := range imgs {
		facts[i] = l.factsOf(img)
		if r, ok := source.ParseRepoURL(facts[i].meta.Source); ok {
			imageRepos = append(imageRepos, r)
		}
	}
	resRepos := reposOf(conf)
	reg := source.RegistrationFor(in.regs, id.Namespace, id.Name, id.Environment)
	var regRepo *source.Repo
	if reg != nil {
		if r, ok := source.ParseRepoName(reg.Repo); ok {
			regRepo = &r
		}
	}
	merged := source.MergeRepo(source.RepoInputs{Image: imageRepos, Resource: resRepos, Registration: regRepo})

	c := computed{target: target, pods: make([]model.CodeSourcePod, 0, len(facts))}
	if len(imgs) > 0 {
		c.platform = imgs[0].Platform
	}
	revIn := source.RevisionInputs{}
	if conf != nil {
		revIn.Resource, revIn.Versions = conf.VCSRevisions, conf.Versions
	}
	liveView := model.CodeLive{Pods: len(facts), Revisions: []model.CodeLiveRevision{}}
	byRev := map[string]*model.CodeLiveRevision{}
	for _, f := range facts {
		in := revIn
		in.Image, in.ImageTag = f.meta.Revision, source.RevisionOfImageRef(f.img.ImageRef)
		rev, basis := "", ""
		if f.img.Container != "" {
			rev, basis = source.PodRevision(in)
		}
		c.pods = append(c.pods, podView(f, rev, basis))
		if rev == "" {
			continue
		}
		if r, ok := byRev[rev]; ok {
			r.Pods++
			continue
		}
		liveView.Revisions = append(liveView.Revisions, model.CodeLiveRevision{Revision: rev, Short: source.ShortRevision(rev), Pods: 1, Basis: basis})
		byRev[rev] = &liveView.Revisions[len(liveView.Revisions)-1]
	}
	if len(facts) == 0 {
		// 认不到 Pod（不在 K8s 里、闲着）：只看服务级的资源属性与版本号
		if rev, basis := source.PodRevision(revIn); rev != "" {
			liveView.Revisions = append(liveView.Revisions, model.CodeLiveRevision{Revision: rev, Short: source.ShortRevision(rev), Basis: basis})
		}
	}
	sort.SliceStable(liveView.Revisions, func(i, j int) bool { return liveView.Revisions[i].Pods > liveView.Revisions[j].Pods })
	liveView.Rolling = len(liveView.Revisions) > 1

	state, missing := source.StateOf(merged.Basis != "", len(liveView.Revisions) > 0)
	c.view = model.ServiceCodeSource{Namespace: id.Namespace, Service: id.Name, Environment: id.Environment, Seen: in.seen[id],
		State: state, Missing: missing, Repo: merged.Repo.FullName, RepoURL: merged.Repo.URL, RepoHost: merged.Repo.Host, RepoBasis: merged.Basis,
		Live: liveView, Hints: hintsOf(facts, conf, merged, missing, len(imgs), in.seen[id])}
	if reg != nil {
		c.view.Subdir = reg.Subdir
		c.view.Registration = registrationView(in.registrationRow(reg))
	}
	if merged.Conflict != nil {
		c.view.Conflict = &model.CodeSourceConflict{
			Discovered: model.CodeRepoClaim{Repo: merged.Conflict.Discovered.FullName, RepoURL: merged.Conflict.Discovered.URL, Basis: merged.Conflict.DiscoveredBasis},
			Registered: model.CodeRepoClaim{Repo: merged.Conflict.Registered.FullName, RepoURL: merged.Conflict.Registered.URL, Basis: source.BasisRegistration},
		}
	}
	c.evidence = evidenceOf(facts, conf, c.pods, imageRepos, resRepos, regRepo, merged)
	return c
}

// factsOf 一个 Pod 的应用容器的镜像标注读得怎样（只查缓存）
func (l *Locator) factsOf(img live.PodImage) podFacts {
	f := podFacts{img: img}
	switch {
	case img.Container == "":
		f.status = ""
	case img.Digest == "":
		f.status = model.CodeImageMetaNoDigest
	case l.d.Images == nil:
		f.status = model.CodeImageMetaNotRead
	default:
		if m, ok := l.d.Images.Lookup(img.Digest, img.Platform); ok {
			f.meta, f.status = m, m.Status
		} else {
			f.status = model.CodeImageMetaNotRead
		}
	}
	return f
}

func podView(f podFacts, rev, basis string) model.CodeSourcePod {
	containers := f.img.Containers
	if containers == nil {
		containers = []string{}
	}
	return model.CodeSourcePod{Pod: f.img.Pod, K8sNamespace: f.img.K8sNamespace, Workload: serviceresolve.ServiceTarget{Kind: f.img.Kind, Workload: f.img.Workload}.WorkloadKey(),
		Container: f.img.Container, ContainerBasis: f.img.ContainerBasis, Containers: containers, Image: f.img.ImageRef, Digest: f.img.Digest,
		Platform: f.img.Platform.String(), Revision: rev, RevisionBasis: basis, ImageMeta: f.status}
}

// reposOf 资源属性 vcs.repository.url.full 的值认出的仓库（认不出的值不要）
func reposOf(conf *apm.ServiceConformance) []source.Repo {
	if conf == nil {
		return nil
	}
	var out []source.Repo
	for _, v := range conf.VCSRepositories {
		if r, ok := source.ParseRepoURL(v); ok {
			out = append(out, r)
		}
	}
	return out
}

func registrationView(r *database.CodeRegistration) *model.CodeRegistrationView {
	if r == nil {
		return nil
	}
	return &model.CodeRegistrationView{Namespace: r.Namespace, Service: r.Service, Environment: r.Env, Repo: r.Repo, Subdir: r.Subdir,
		UpdatedAt: database.Stamp(r.UpdatedAt)}
}

// hasKey 体检带回的资源属性键里有这个属性（现行名或旧名）
func hasKey(conf *apm.ServiceConformance, a apm.ResourceAttr) bool {
	for _, n := range a.Names() {
		if slices.Contains(conf.ResourceKeys, n) {
			return true
		}
	}
	return false
}
