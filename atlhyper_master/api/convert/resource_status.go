package convert

import (
	"sort"

	"k8s.io/apimachinery/pkg/api/resource"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// 网络、存储、配额几类的状态（清单的状态点、「不正常的」筛选与左侧的个数共用这几条规则）

// ServiceStatus 后面的 Pod：都就绪 / 部分就绪 / 一个都没就绪 / 选不到 Pod；
// 没有选择器的（ExternalName、手配端点）有后端时按后端判，没有后端时不判
func ServiceStatus(src *cluster.Service) model.ViewStatus {
	if len(src.Selector) == 0 && (src.Backends == nil || src.Backends.Summary.Total == 0) {
		return model.ViewStatus{Tone: model.ToneOK, Code: "no_selector"}
	}
	if src.Backends == nil {
		return model.ViewStatus{Tone: model.ToneUnknown, Code: "unknown"}
	}
	ready, total := src.Backends.Summary.Ready, src.Backends.Summary.Total
	switch {
	case total == 0:
		return model.ViewStatus{Tone: model.ToneWarn, Code: "no_pods"}
	case ready == 0:
		return model.ViewStatus{Tone: model.ToneCrit, Code: "no_ready"}
	case ready < total:
		return model.ViewStatus{Tone: model.ToneWarn, Code: "partial"}
	}
	return model.ViewStatus{Tone: model.ToneOK, Code: "ready"}
}

// ingressBackendStatus Ingress 一行指向的 Service：不存在 / 没有就绪的 Pod / 部分就绪 / 正常；不指向 Service 的不判
func ingressBackendStatus(svc *cluster.Service, name string) model.ViewStatus {
	if name == "" {
		return model.ViewStatus{Tone: model.ToneUnknown, Code: "unknown"}
	}
	if svc == nil {
		return model.ViewStatus{Tone: model.ToneCrit, Code: "backend_missing"}
	}
	switch ServiceStatus(svc).Code {
	case "no_ready", "no_pods":
		return model.ViewStatus{Tone: model.ToneCrit, Code: "backend_down"}
	case "partial":
		return model.ViewStatus{Tone: model.ToneWarn, Code: "backend_partial"}
	case "unknown":
		return model.ViewStatus{Tone: model.ToneUnknown, Code: "unknown"}
	}
	return model.ViewStatus{Tone: model.ToneOK, Code: "ready"}
}

// PVStatus 卷的阶段：已绑定、可用为正常；已释放（等人处理）为警告；失败为错误
func PVStatus(phase string) model.ViewStatus {
	switch phase {
	case "Bound":
		return model.ViewStatus{Tone: model.ToneOK, Code: "bound"}
	case "Available":
		return model.ViewStatus{Tone: model.ToneOK, Code: "available"}
	case "Released":
		return model.ViewStatus{Tone: model.ToneWarn, Code: "released"}
	case "Pending":
		return model.ViewStatus{Tone: model.ToneWarn, Code: "pending"}
	case "Failed":
		return model.ViewStatus{Tone: model.ToneCrit, Code: "failed"}
	}
	return model.ViewStatus{Tone: model.ToneUnknown, Code: "unknown"}
}

// PVCStatus 申领的阶段：已绑定正常；等待绑定为警告；卷丢了为错误
func PVCStatus(phase string) model.ViewStatus {
	switch phase {
	case "Bound":
		return model.ViewStatus{Tone: model.ToneOK, Code: "bound"}
	case "Pending":
		return model.ViewStatus{Tone: model.ToneWarn, Code: "pending"}
	case "Lost":
		return model.ViewStatus{Tone: model.ToneCrit, Code: "lost"}
	}
	return model.ViewStatus{Tone: model.ToneUnknown, Code: "unknown"}
}

// quotaNearRatio 配额用到这个比例算「快满了」
const quotaNearRatio = 0.9

func quotaTone(ratio float64) model.Tone {
	switch {
	case ratio >= 1:
		return model.ToneCrit
	case ratio >= quotaNearRatio:
		return model.ToneWarn
	}
	return ""
}

// quotaUsage 配额每一项的已用 / 上限与占比（占比高的在前，读不懂的排最后，同档按名字），以及整体状态（看最高的一项）
func quotaUsage(hard, used map[string]string) ([]model.QuotaUsage, model.ViewStatus) {
	out := make([]model.QuotaUsage, 0, len(hard))
	top := -1.0
	for name, h := range hard {
		u := used[name]
		if u == "" {
			u = "0"
		}
		item := model.QuotaUsage{Resource: name, Used: u, Hard: h}
		hq, err1 := resource.ParseQuantity(h)
		uq, err2 := resource.ParseQuantity(u)
		if err1 == nil && err2 == nil && hq.Sign() > 0 {
			r := uq.AsApproximateFloat64() / hq.AsApproximateFloat64()
			item.Ratio, item.Tone = &r, quotaTone(r)
			if r > top {
				top = r
			}
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := out[i].Ratio, out[j].Ratio
		switch {
		case ri != nil && rj != nil && *ri != *rj:
			return *ri > *rj
		case (ri == nil) != (rj == nil):
			return ri != nil
		}
		return out[i].Resource < out[j].Resource
	})
	switch {
	case top < 0:
		return out, model.ViewStatus{Tone: model.ToneUnknown, Code: "unknown"}
	case top >= 1:
		return out, model.ViewStatus{Tone: model.ToneCrit, Code: "at_limit"}
	case top >= quotaNearRatio:
		return out, model.ViewStatus{Tone: model.ToneWarn, Code: "near_limit"}
	}
	return out, model.ViewStatus{Tone: model.ToneOK, Code: "ok"}
}
