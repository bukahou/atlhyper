// cluster.Deployment → model.DeploymentItem / model.DeploymentDetail 转换函数
package convert

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// DeploymentItemAt 转换为列表项（扁平），latest = 变更记录里每个对象最近一次发布的时间（实体键 → 时间）
func DeploymentItemAt(src *cluster.Deployment, latest map[string]time.Time) model.DeploymentItem {
	image := ""
	if len(src.Template.Containers) > 0 {
		image = src.Template.Containers[0].Image
	}

	return model.DeploymentItem{
		Name:       src.Summary.Name,
		Namespace:  src.Summary.Namespace,
		Image:      image,
		ImageText:  imageText(image),
		Replicas:   fmt.Sprintf("%d/%d", src.Summary.Ready, src.Summary.Replicas),
		LabelCount: len(src.Labels),
		AnnoCount:  len(src.Annotations),
		CreatedAt:  src.Summary.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		ReadyText:  readyText(src.Summary.Ready, DeploymentCounts(src).Desired),
		UpdatedAt:  updatedAt(latest, aiops.EntityKey(src.Summary.Namespace, "deployment", src.Summary.Name), lastRollout(src)),
		Status:     DeploymentCounts(src).Status,
	}
}

// lastRollout 最近一次发布：K8s 在 Progressing 里记的最近一次有进展的时刻，换完之后停在换完的那一刻（扩缩容不动它，回滚会动）。
// 没有这一条（没有设发布时限），或记的是暂停、继续的时刻时，取创建时间
func lastRollout(src *cluster.Deployment) time.Time {
	for _, c := range src.Status.Conditions {
		if c.Type == "Progressing" && c.Reason != "DeploymentPaused" && c.Reason != "DeploymentResumed" && !c.LastUpdateTime.IsZero() {
			return c.LastUpdateTime
		}
	}
	return src.Summary.CreatedAt
}

// DeploymentItems 转换多个 Deployment 为列表项
func DeploymentItems(src []cluster.Deployment) []model.DeploymentItem {
	return DeploymentItemsAt(src, nil)
}

// DeploymentItemsAt 同上，带变更记录里每个对象最近一次发布的时间
func DeploymentItemsAt(src []cluster.Deployment, latest map[string]time.Time) []model.DeploymentItem {
	if src == nil {
		return []model.DeploymentItem{}
	}
	result := make([]model.DeploymentItem, len(src))
	for i := range src {
		result[i] = DeploymentItemAt(&src[i], latest)
	}
	return result
}
