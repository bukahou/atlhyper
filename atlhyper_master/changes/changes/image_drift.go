package changes

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// Pod 镜像就地改动 / 与模板不一致（一处规则：变更记录与故障链的证据共用）。
//
// Pod 的 spec 里只有镜像能就地改（kubectl set image pod、准入改写），正常发布是建新 Pod，所以同一个 Pod（命名空间 + 名字 + 创建时刻）
// 前后两份快照里某个容器的镜像不同，就是一次就地改动。主控刚启动、没见过上一份时，按库里这个 Pod 最近记下的镜像比；
// 库里没有时按模板比（只比模板里有的同名容器，注入的旁路容器不比；滚动更新中、属主这一轮没采到时不比模板）。
//
// 快照里容器的镜像是 Agent 从容器状态取的运行中的镜像（容器还没起来时是 spec 里写的）：钉了摘要的镜像跑起来后常报成镜像 ID（sha256:…），
// 运行时还会补全默认仓库与标签。所以比之前先认写法：镜像 ID 只和镜像 ID 比，与引用（含模板）不比；引用之间按 SameImage 比。

// podImageHistoryLimit 主控启动时读回最近的就地改动记录的条数上限（保留期内）
const podImageHistoryLimit = 2000

// podImageState 一个 Pod 的各容器镜像与能比的模板
type podImageState struct {
	created time.Time
	images  map[string]string // 容器名 → 镜像（运行中的；没起来时是 spec 里写的）
	// templates 模板里同名容器的镜像；比不了模板（见 PodTemplateImages）时为 nil
	templates map[string]string
}

// ImageDrift 一个容器现在的镜像与模板不一致
type ImageDrift struct {
	Container string
	Image     string
	Template  string
}

// PodImageDrifts Pod 现在与模板不一致的容器（按容器在 spec 里的先后）；比不了模板时为 nil
func PodImageDrifts(snap *cluster.ClusterSnapshot, pod *cluster.Pod) []ImageDrift {
	templates := PodTemplateImages(snap, pod)
	if templates == nil {
		return nil
	}
	var out []ImageDrift
	for _, c := range pod.Containers {
		if tpl, ok := templates[c.Name]; ok && imageDiffers(c.ConfiguredImage(), tpl) {
			out = append(out, ImageDrift{Container: c.Name, Image: c.ConfiguredImage(), Template: tpl})
		}
	}
	return out
}

// PodTemplateImages 管这个 Pod 的模板里各容器的镜像（容器名 → 镜像）；比不了时为 nil：
//   - Pod 与属主（Deployment 还要 ReplicaSet）这一轮不是采到的（沿用上一轮或没采到）；
//   - 属主不是 Deployment（经 ReplicaSet）/ StatefulSet / DaemonSet；
//   - 属主在滚动更新中、或暂停着（Pod 本来就可能与模板不同）；
//   - Deployment 的 Pod 不属于当前版本的 ReplicaSet（版本号最大的那个；旧版 Agent 不报版本号时比不了）
func PodTemplateImages(snap *cluster.ClusterSnapshot, pod *cluster.Pod) map[string]string {
	if snap == nil || pod == nil {
		return nil
	}
	ns := pod.Summary.Namespace
	switch pod.Summary.OwnerKind {
	case "ReplicaSet":
		if !snap.OwnedPodsCollected("Deployment") || !snap.WorkloadsCollected("Deployment") {
			return nil
		}
		rs := findReplicaSet(snap, ns, pod.Summary.OwnerName)
		if rs == nil || rs.OwnerKind != "Deployment" || !currentRevision(snap, rs) {
			return nil
		}
		for i := range snap.Deployments {
			d := &snap.Deployments[i]
			if d.Summary.Namespace == ns && d.Summary.Name == rs.OwnerName {
				if d.IsUpdating() || d.IsPaused() {
					return nil
				}
				return containerImages(d.Template)
			}
		}
	case "StatefulSet":
		if !snap.OwnedPodsCollected("StatefulSet") || !snap.WorkloadsCollected("StatefulSet") {
			return nil
		}
		for i := range snap.StatefulSets {
			s := &snap.StatefulSets[i]
			if s.Summary.Namespace == ns && s.Summary.Name == pod.Summary.OwnerName {
				if s.IsUpdating() || (s.Status.UpdateRevision != "" && s.Status.CurrentRevision != s.Status.UpdateRevision) {
					return nil
				}
				return containerImages(s.Template)
			}
		}
	case "DaemonSet":
		if !snap.OwnedPodsCollected("DaemonSet") || !snap.WorkloadsCollected("DaemonSet") {
			return nil
		}
		for i := range snap.DaemonSets {
			d := &snap.DaemonSets[i]
			if d.Summary.Namespace == ns && d.Summary.Name == pod.Summary.OwnerName {
				if d.IsUpdating() {
					return nil
				}
				return containerImages(d.Template)
			}
		}
	}
	return nil
}

func findReplicaSet(snap *cluster.ClusterSnapshot, ns, name string) *cluster.ReplicaSet {
	for i := range snap.ReplicaSets {
		if rs := &snap.ReplicaSets[i]; rs.Namespace == ns && rs.Name == name {
			return rs
		}
	}
	return nil
}

// currentRevision 这个 ReplicaSet 是它的 Deployment 当前的版本：版本号是同一个 Deployment 名下最大的
func currentRevision(snap *cluster.ClusterSnapshot, rs *cluster.ReplicaSet) bool {
	mine, err := strconv.Atoi(rs.Revision)
	if err != nil {
		return false
	}
	for i := range snap.ReplicaSets {
		o := &snap.ReplicaSets[i]
		if o.Namespace != rs.Namespace || o.OwnerKind != "Deployment" || o.OwnerName != rs.OwnerName {
			continue
		}
		if n, err := strconv.Atoi(o.Revision); err == nil && n > mine {
			return false
		}
	}
	return true
}

func containerImages(tpl cluster.PodTemplate) map[string]string {
	out := make(map[string]string, len(tpl.Containers))
	for _, c := range tpl.Containers {
		out[c.Name] = c.Image
	}
	return out
}

// imageDiffers 两个镜像能比、且确实不同：有一边为空、或一边是镜像 ID 另一边是引用（写法不同，比不了）时不算不同
func imageDiffers(a, b string) bool {
	if a == "" || b == "" || isImageID(a) != isImageID(b) {
		return false
	}
	return !SameImage(a, b)
}

// isImageID 是镜像 ID（sha256:…，容器运行时给的），不是仓库引用
func isImageID(ref string) bool { return strings.HasPrefix(ref, "sha256:") }

// SameImage 两个镜像引用指的是同一个：默认仓库的前缀（docker.io/、docker.io/library/）与没写的 latest 标签不算差别；
// 一边带摘要、另一边没带时只比摘要之前的部分（准入把标签钉成摘要不算改动）
func SameImage(a, b string) bool {
	a, b = withDefaultTag(trimDefaultRegistry(a)), withDefaultTag(trimDefaultRegistry(b))
	if a == b {
		return true
	}
	ad, bd := strings.Contains(a, "@"), strings.Contains(b, "@")
	if ad != bd {
		return beforeDigest(a) == beforeDigest(b)
	}
	return false
}

func trimDefaultRegistry(ref string) string {
	for _, p := range []string{"docker.io/library/", "index.docker.io/library/", "docker.io/", "index.docker.io/"} {
		if strings.HasPrefix(ref, p) {
			return strings.TrimPrefix(ref, p)
		}
	}
	return ref
}

// withDefaultTag 引用没写标签也没写摘要时补上 latest（镜像 ID 原样）
func withDefaultTag(ref string) string {
	if ref == "" || isImageID(ref) || strings.Contains(ref, "@") {
		return ref
	}
	if strings.Contains(ref[strings.LastIndex(ref, "/")+1:], ":") {
		return ref
	}
	return ref + ":latest"
}

func beforeDigest(ref string) string {
	if i := strings.Index(ref, "@"); i >= 0 {
		return ref[:i]
	}
	return ref
}

// newPodImageStates 这份快照里各 Pod 的镜像（Pod 这一类这一轮没采到时不建，由 carryStale 沿用上一份）
func newPodImageStates(snap *cluster.ClusterSnapshot) map[string]podImageState {
	out := make(map[string]podImageState, len(snap.Pods))
	for i := range snap.Pods {
		p := &snap.Pods[i]
		images := make(map[string]string, len(p.Containers))
		for i := range p.Containers {
			images[p.Containers[i].Name] = p.Containers[i].ConfiguredImage()
		}
		out[aiops.EntityKey(p.Summary.Namespace, "pod", p.Summary.Name)] = podImageState{
			created: p.Summary.CreatedAt, images: images, templates: PodTemplateImages(snap, p),
		}
	}
	return out
}

// podImageDetail 一次就地改动的详情：from 为空 = 没见过之前的镜像，只知道与模板不一致；restored = 换回了模板写的
func podImageDetail(container, from, to string, templates map[string]string) map[string]any {
	detail := map[string]any{"container": container, "from": from, "to": to, "restored": false}
	if tpl, ok := templates[container]; ok {
		detail["template"] = tpl
		detail["restored"] = from != "" && SameImage(to, tpl)
	}
	return detail
}

// diffPodImages 两份都采到了 Pod 时，同一个 Pod（创建时刻相同）里镜像变了的容器各记一条
func diffPodImages(prev, curr snapshotState) []change {
	if !curr.podsKnown || prev.podsUnseen {
		return nil
	}
	var out []change
	for key, now := range curr.pods {
		before, ok := prev.pods[key]
		if !ok || !before.created.Equal(now.created) {
			continue // 新建的、同名重建的不算就地改动
		}
		for name, img := range now.images {
			if old, ok := before.images[name]; ok && imageDiffers(old, img) {
				out = append(out, change{kind: KindPodImageChanged, entityKey: key, detail: podImageDetail(name, old, img, now.templates), since: prev.at})
			}
		}
	}
	return out
}

// podImageRecord 库里一条就地改动记录里比对要用的部分
type podImageRecord struct {
	at        time.Time
	container string
	to        string
}

// baselinePodImages 主控启动后第一份采到 Pod 的快照：没有上一份可比，按库里这个 Pod 最近记下的镜像比（停机期间又改了 / 换回来了），
// 库里没有这个 Pod 的记录时按模板比（与模板不一致记一条，from 为空）。读库失败时这一轮不记（免得重复记）
func (r *ChangeRecorder) baselinePodImages(ctx context.Context, clusterID string, st snapshotState) []change {
	rows, err := r.repo.List(ctx, database.ChangeEventQuery{ClusterID: clusterID, Kinds: []string{KindPodImageChanged}, Since: r.now().Add(-Keep), Limit: podImageHistoryLimit})
	if err != nil {
		log.Warn("读最近的 Pod 镜像改动记录失败，这次不比 Pod 的镜像", "cluster", clusterID, "err", err)
		return nil
	}
	latest := map[string]podImageRecord{} // 实体键 + 容器 → 最近一条（List 按时间倒序）
	for _, row := range rows {
		var d struct {
			Container string `json:"container"`
			To        string `json:"to"`
		}
		if json.Unmarshal([]byte(row.Detail), &d) != nil || d.Container == "" {
			continue
		}
		if _, seen := latest[row.EntityKey+"\x00"+d.Container]; !seen {
			latest[row.EntityKey+"\x00"+d.Container] = podImageRecord{at: row.At, container: d.Container, to: d.To}
		}
	}
	var out []change
	for key, pod := range st.pods {
		for name, img := range pod.images {
			rec, ok := latest[key+"\x00"+name]
			if ok && !rec.at.Before(pod.created) { // 记录晚于这个 Pod 创建：是这个 Pod 的
				if imageDiffers(rec.to, img) {
					out = append(out, change{kind: KindPodImageChanged, entityKey: key, detail: podImageDetail(name, rec.to, img, pod.templates), since: rec.at})
				}
				continue
			}
			if tpl, ok := pod.templates[name]; ok && imageDiffers(img, tpl) {
				out = append(out, change{kind: KindPodImageChanged, entityKey: key, detail: podImageDetail(name, "", img, pod.templates), since: pod.created})
			}
		}
	}
	return out
}
