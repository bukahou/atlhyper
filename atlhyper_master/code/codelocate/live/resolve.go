package live

import (
	"slices"

	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/code/codelocate/source"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// 认出应用容器的依据
const (
	ContainerFromData       = "data"       // 数据带的 k8s.container.name
	ContainerOnly           = "single"     // Pod 里只有这一个容器（不算 init）
	ContainerFromAnnotation = "annotation" // 只有这一个容器的镜像标注里有 source
)

// PodImage 一个 Pod 认到的应用容器与它的镜像
type PodImage struct {
	Pod, K8sNamespace, Node string
	// Kind / Workload 这个 Pod 所属的工作负载（ReplicaSet 换成 Deployment）；认不出为空
	Kind, Workload string
	// Container 认到的应用容器；认不准时为空，Containers 列出全部（不含 init）
	Container      string
	ContainerBasis string
	Containers     []string
	// ImageRef 应用容器 spec 里写的镜像引用（没有时用运行中的）；Repository / Digest 从容器状态的 imageID 拆（只有摘要时仓库按 ImageRef）
	ImageRef, Repository, Digest string
	// Platform Pod 所在节点的平台（快照里没有这个节点时为空）
	Platform imagemeta.Platform
}

// AnnotationLookup 认容器的最后一步：这个镜像的标注里有没有 source（调用方查缓存，⛔ 不发请求）
type AnnotationLookup func(repository, digest string, p imagemeta.Platform) bool

// ServicePods 一个服务（命名空间，服务名，环境）按服务名对应规则认到的 Pod（落点见 serviceresolve.ResolveServiceEnv）与各自的应用容器。
// dataContainers 是数据带的 k8s.container.name（接入体检取到的）；认容器依次：数据带的、Pod 里只有一个的、只有一个带 source 标注的；
// 都不行时不猜（⛔ 不按名字认 sidecar）
func ServicePods(snap *cluster.ClusterSnapshot, namespace, name, env string, dataContainers []string, hasSource AnnotationLookup) (serviceresolve.ServiceTarget, []PodImage) {
	if snap == nil {
		return serviceresolve.ServiceTarget{}, nil
	}
	r := serviceresolve.Of(snap)
	target := r.ResolveServiceEnv(namespace, name, &env)
	platforms := nodePlatforms(snap)
	out := make([]PodImage, 0, len(target.Pods))
	for _, p := range target.Pods {
		img := PodImage{Pod: p.Summary.Name, K8sNamespace: p.Summary.Namespace, Node: p.Summary.NodeName, Platform: platforms[p.Summary.NodeName]}
		img.Kind, img.Workload = r.PodWorkload(p.Summary.Namespace, p.Summary.Name)
		c, basis := appContainer(p, dataContainers, img.Platform, hasSource)
		if c == nil {
			for _, x := range p.Containers {
				img.Containers = append(img.Containers, x.Name)
			}
		} else {
			img.Container, img.ContainerBasis = c.Name, basis
			img.Containers = []string{c.Name}
			img.ImageRef, img.Repository, img.Digest = ImageOf(c)
		}
		out = append(out, img)
	}
	return target, out
}

// ImageOf 一个容器的镜像引用、仓库路径与摘要
func ImageOf(c *cluster.PodContainerDetail) (ref, repository, digest string) {
	ref = c.SpecImage
	if ref == "" {
		ref = c.Image
	}
	repository, digest = source.ParseImageID(c.ImageID)
	if repository == "" && digest != "" {
		repository = source.ImageRepository(ref)
	}
	return ref, repository, digest
}

// appContainer 认应用容器（规则见 ServicePods）；认不准为 nil
func appContainer(p *cluster.Pod, dataContainers []string, plat imagemeta.Platform, hasSource AnnotationLookup) (*cluster.PodContainerDetail, string) {
	if c := only(p, func(c *cluster.PodContainerDetail) bool { return slices.Contains(dataContainers, c.Name) }); c != nil {
		return c, ContainerFromData
	}
	if len(dataContainers) > 0 {
		return nil, "" // 数据说了是哪个容器、却对不上（或对上几个）：不往下猜
	}
	if len(p.Containers) == 1 {
		return &p.Containers[0], ContainerOnly
	}
	if hasSource != nil {
		if c := only(p, func(c *cluster.PodContainerDetail) bool {
			_, repo, digest := ImageOf(c)
			return hasSource(repo, digest, plat)
		}); c != nil {
			return c, ContainerFromAnnotation
		}
	}
	return nil, ""
}

// only Pod 里满足条件的容器只有一个时返回它
func only(p *cluster.Pod, ok func(*cluster.PodContainerDetail) bool) *cluster.PodContainerDetail {
	var hit *cluster.PodContainerDetail
	for i := range p.Containers {
		if ok(&p.Containers[i]) {
			if hit != nil {
				return nil
			}
			hit = &p.Containers[i]
		}
	}
	return hit
}

// nodePlatforms 快照里各节点的平台
func nodePlatforms(snap *cluster.ClusterSnapshot) map[string]imagemeta.Platform {
	out := make(map[string]imagemeta.Platform, len(snap.Nodes))
	for _, n := range snap.Nodes {
		out[n.Summary.Name] = imagemeta.Platform{OS: n.Info.OperatingSystem, Architecture: n.Info.Architecture}
	}
	return out
}
