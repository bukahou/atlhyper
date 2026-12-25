package releasecompare

import (
	"context"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// LatestRelease 服务在 [from, to] 里最近的一次发布，带前后对比与现在怎么样；这段时间没有发布、认不出工作负载、没有快照时为 nil。
// 与发布卡片同一份数：两段服务统计走同一条查询通道与缓存
func (c *Comparer) LatestRelease(ctx context.Context, clusterID, namespace, name string, from, to time.Time) (*model.LatestRelease, error) {
	snap, _, items, err := c.rollouts(ctx, clusterID, namespace, name, from, to)
	if errors.Is(err, ErrNoSnapshot) || err == nil && len(items) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	it := items[0]
	at, err := time.Parse(time.RFC3339, it.At)
	if err != nil {
		return nil, fmt.Errorf("发布时刻 %q: %w", it.At, err)
	}
	out := &model.LatestRelease{ServiceRelease: model.ServiceRelease{At: it.At, Change: it, Compare: c.judge(ctx, snap, clusterID, namespace, name, it, at, c.d.Now().UTC())}}
	out.Now = nowVersus(out.Compare.Verdict, snap, namespace, name)
	return out, nil
}

// nowVersus 判成变坏的那几项，现在（快照那一段的统计）还高不高过当时的上沿；现在的请求数不满样本门槛时说不出
func nowVersus(v *model.ReleaseVerdict, snap *cluster.ClusterSnapshot, namespace, name string) string {
	if v == nil || v.Status != model.ReleaseVerdictWorse || snap.OTel == nil {
		return ""
	}
	var now model.ReleaseWindow
	fillWindow(&now, snap.OTel.APMServices, namespace, name)
	if now.Requests < int64(VerdictMinRequests) {
		return ""
	}
	for _, judged := range v.Metrics {
		for _, m := range verdictMetrics {
			if judged.Worse && m.name == judged.Metric && m.after(&now) > judged.High {
				return model.ReleaseStillWorse
			}
		}
	}
	return model.ReleaseRecovered
}
