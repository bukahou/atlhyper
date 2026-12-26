// atlhyper_master_v2/model/ops_preview.go
// 写操作弹窗里的事实与提醒（GET /api/v2/ops/preview）：后端给代码和参数，句子在前端
package model

import "errors"

// 能预览的「类型 + 动作」（允许名单，与现有的写接口一一对应）
var opsPreviewAllowed = map[string][]string{
	"deployment":  {"scale", "restart", "image"},
	"statefulset": {"restart"},
	"daemonset":   {"restart"},
	"pod":         {"restart"},
	"node":        {"cordon", "uncordon"},
}

// OpsPreviewAllowed 这个类型能不能预览这个动作
func OpsPreviewAllowed(kind, action string) bool {
	for _, a := range opsPreviewAllowed[kind] {
		if a == action {
			return true
		}
	}
	return false
}

// 事实与提醒的代码（参数见各行注释）
const (
	PreviewReplicasNow     = "preview.replicas_now"     // {value, ready}：现在应有几个、几个就绪
	PreviewPodsOnNode      = "preview.pods_on_node"     // {count}：节点上正在跑的 Pod
	PreviewOwner           = "preview.owner"            // {kind, name}：Pod 属于谁（小写类型）
	PreviewOnlyInstance    = "preview.only_instance"    // {kind, name}：提醒：它是这个控制器唯一的实例
	PreviewNoOwner         = "preview.no_owner"         // {}：提醒：没有控制器，删掉不会再建
	PreviewNotReady        = "preview.not_ready"        // {value, ready}：提醒：现在就有没就绪的
	PreviewAlreadyCordoned = "preview.already_cordoned" // {}：提醒：已经封锁了
	PreviewNotCordoned     = "preview.not_cordoned"     // {}：提醒：没有封锁
	PreviewHPAManaged      = "preview.hpa_managed"      // {hpa, min, max}：提醒：归 HPA 管，手动调的副本数会被改回
)

// AllPreviewCodes 全部代码（与规格的 OpsPreviewCode 枚举对账）
func AllPreviewCodes() []string {
	return []string{PreviewReplicasNow, PreviewPodsOnNode, PreviewOwner, PreviewOnlyInstance, PreviewNoOwner, PreviewNotReady, PreviewAlreadyCordoned, PreviewNotCordoned, PreviewHPAManaged}
}

var (
	// ErrPreviewNotAllowed 这个类型不能预览这个动作
	ErrPreviewNotAllowed = errors.New("这个类型不支持这个动作")
	// ErrPreviewTargetNotFound 快照里没有这个对象
	ErrPreviewTargetNotFound = errors.New("找不到这个对象")
)

// OpsPreviewRequest 预览哪个对象的哪个动作（node 的 Namespace 为空）；调副本数时 Replicas 是弹窗里填的数（还没填为 nil）
type OpsPreviewRequest struct {
	Kind      string
	Action    string
	Namespace string
	Name      string
	Replicas  *int32
}

// OpsPreview 一个操作弹窗要显示的事实与提醒
type OpsPreview struct {
	Kind     string   `json:"kind"`
	Action   string   `json:"action"`
	Facts    []Phrase `json:"facts"`
	Warnings []Phrase `json:"warnings"`
	// Containers 换镜像时可选的容器与现在的镜像；其余动作为空数组
	Containers []PreviewContainer `json:"containers"`
	// Argo 工作负载归 Argo CD 管时，这个动作做了会不会被改回（与方案同一个判断）；资源页只提醒、不拦。
	// 动作要填的值（副本数、镜像）还没给时只有判断，GitEdits 为空；不归 Argo 管、或不是工作负载时为 null
	Argo *PlanArgo `json:"argo"`
	// Impact 动几个 Pod、各节点还空多少申请量、改完放不放得下（与方案批准前的预览同一个算法）：
	// 调副本数填了数、重启时给；其余为 null
	Impact *PlanImpact `json:"impact"`
}

// PreviewContainer 一个容器与它现在的镜像
type PreviewContainer struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	// Sidecar 写成初始化容器、一直跑到 Pod 结束的：列出来，还不能在这里换它的镜像
	Sidecar bool `json:"sidecar"`
}
