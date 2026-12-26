package changes

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/codelocate/source"
	"AtlHyper/atlhyper_master_v2/model"
)

// ReleaseWithin 同一个应用的几个组件隔多久以内换到同一个版本算同一次发布（各组件的镜像分别构建完，会先后同步）
const ReleaseWithin = 10 * time.Minute

// digestShown 只有摘要的镜像写摘要的前几位
const digestShown = 12

// VersionOf 一次发布换镜像的前后两版：几个容器一起换时看第一个（sidecar 不算：它的版本不是服务的版本），同一个容器连着换了几版时从第一版到最后一版。
// 没换镜像、或两版写出来一样（只换了镜像仓库）时为 nil
func VersionOf(detail json.RawMessage) *model.ChangeVersion {
	from, to := FirstImageChange(detail)
	a, b := versionLabel(from), versionLabel(to)
	if a == "" || b == "" || a == b {
		return nil
	}
	if source.RevisionOfImageRef(from) != "" && source.RevisionOfImageRef(to) != "" {
		a, b = withoutSharedPrefix(a, b)
	}
	return &model.ChangeVersion{From: a, To: b}
}

// FirstImageChange 第一个换了镜像的主容器：最早的旧镜像与最后的新镜像
func FirstImageChange(detail json.RawMessage) (from, to string) {
	var d struct {
		Images   []imageChange `json:"images"`
		Sidecars []string      `json:"sidecars"`
	}
	if json.Unmarshal(detail, &d) != nil {
		return "", ""
	}
	d.Images = slices.DeleteFunc(d.Images, func(c imageChange) bool { return slices.Contains(d.Sidecars, c.Container) })
	if len(d.Images) == 0 {
		return "", ""
	}
	from = d.Images[0].From
	for _, img := range d.Images {
		if img.Container == d.Images[0].Container {
			to = img.To
		}
	}
	return from, to
}

// versionLabel 镜像的版本：标签；没有标签时是摘要的前几位
func versionLabel(ref string) string {
	if tag := source.ImageTag(ref); tag != "" {
		return tag
	}
	if _, digest := source.ParseImageID(ref); digest != "" {
		hex := digest[strings.Index(digest, ":")+1:]
		return hex[:min(digestShown, len(hex))]
	}
	return ""
}

// withoutSharedPrefix 去掉两版共有的、以「-」分开的开头几段（dev-2d63177 与 dev-cd2e042 → 2d63177 与 cd2e042）
func withoutSharedPrefix(a, b string) (string, string) {
	for {
		ha, ra, okA := strings.Cut(a, "-")
		hb, rb, okB := strings.Cut(b, "-")
		if !okA || !okB || ha != hb {
			return a, b
		}
		a, b = ra, rb
	}
}

// ReleaseRows 变更（最新的在前）→ 列表的行：同一次发布的几个组件合成一行，排在最晚那个组件的位置，其余一条一行
func ReleaseRows(items []model.ChangeItem) []model.ChangeRow {
	rows := make([]model.ChangeRow, 0, len(items))
	open := map[releaseKey]int{} // 这次发布 → rows 里最近一行的下标
	for _, it := range items {
		key, ok := releaseKeyOf(it)
		if ok {
			if i, seen := open[key]; seen && joinsRelease(rows[i], it) {
				rows[i].Items = append(rows[i].Items, it)
				continue
			}
			open[key] = len(rows)
		}
		rows = append(rows, model.ChangeRow{ID: it.ID, At: it.At, Items: []model.ChangeItem{it}})
	}
	for i := range rows {
		if len(rows[i].Items) > 1 {
			rows[i].Release = releaseOf(rows[i].Items)
		}
	}
	return rows
}

// releaseKey 同一次发布：同一个应用、换到同一个版本
type releaseKey struct{ app, version string }

func releaseKeyOf(it model.ChangeItem) (releaseKey, bool) {
	if it.Kind != KindRollout || it.Version == nil {
		return releaseKey{}, false
	}
	_, to := FirstImageChange(it.Detail)
	return releaseKey{app: releaseApp(it), version: versionLabel(to)}, true
}

// releaseApp 对象归的 Argo 应用；不是 Argo 同步的按命名空间
func releaseApp(it model.ChangeItem) string {
	var d struct {
		ArgoApp string `json:"argoApp"`
	}
	if json.Unmarshal(it.Detail, &d) == nil && d.ArgoApp != "" {
		return d.ArgoApp
	}
	return it.Entity.Namespace
}

// joinsRelease 离这一行最晚的组件不久、且这个组件还不在这一行里（换过去、换回来、再换过去是几次发布）
func joinsRelease(row model.ChangeRow, it model.ChangeItem) bool {
	last, err1 := time.Parse(time.RFC3339, row.At)
	at, err2 := time.Parse(time.RFC3339, it.At)
	if err1 != nil || err2 != nil || last.Sub(at) > ReleaseWithin {
		return false
	}
	for _, have := range row.Items {
		if have.Entity.Key == it.Entity.Key {
			return false
		}
	}
	return true
}

func releaseOf(items []model.ChangeItem) *model.ChangeRelease {
	out := &model.ChangeRelease{App: releaseApp(items[0]), Version: *items[0].Version, Components: make([]string, 0, len(items))}
	for _, it := range items {
		out.Components = append(out.Components, it.Entity.Name)
		if it.Version.From != out.Version.From {
			out.Version.From = ""
		}
	}
	sort.Strings(out.Components)
	trimSharedName(out.Components)
	return out
}

// trimSharedName 几个名字都有的、以「-」分开的开头几段不写
func trimSharedName(names []string) {
	for {
		head, _, ok := strings.Cut(names[0], "-")
		if !ok {
			return
		}
		for _, n := range names {
			if rest, found := strings.CutPrefix(n, head+"-"); !found || rest == "" {
				return
			}
		}
		for i := range names {
			names[i] = names[i][len(head)+1:]
		}
	}
}
