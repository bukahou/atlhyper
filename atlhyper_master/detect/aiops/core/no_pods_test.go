package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 要几个副本、却一个 Pod 都没有：有过 Pod 的满三分钟，刚建出来、停着又开起来的满十分钟；缩到 0 的、换版本短暂没有的不算
func TestPodlessWorkloads(t *testing.T) {
	start := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	old, fresh := start.Add(-24*time.Hour), start.Add(-time.Minute)
	type step struct {
		until         time.Duration // 到什么时候为止都这样（每 30 秒一份）
		desired, pods int
	}
	for _, c := range []struct {
		name    string
		created time.Time
		steps   []step
		want    bool
	}{
		{"配额用完：Pod 没了，建不出新的", old, []step{{time.Minute, 2, 2}, {5 * time.Minute, 2, 0}}, true},
		{"主控刚起来就看到没有", old, []step{{4 * time.Minute, 2, 0}}, true},
		{"先停旧的再起新的，两分钟没有", old, []step{{time.Minute, 2, 2}, {3 * time.Minute, 2, 0}, {8 * time.Minute, 2, 1}}, false},
		{"人缩到 0", old, []step{{time.Minute, 2, 2}, {20 * time.Minute, 0, 0}}, false},
		{"刚建出来五分钟", fresh, []step{{5 * time.Minute, 2, 0}}, false},
		{"建出来十二分钟，一直一个都没有", fresh, []step{{12 * time.Minute, 2, 0}}, true},
		{"缩到 0 又开起来，五分钟", old, []step{{time.Minute, 2, 2}, {5 * time.Minute, 0, 0}, {10 * time.Minute, 2, 0}}, false},
		{"Pod 在，只是还排不上节点", old, []step{{20 * time.Minute, 2, 1}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, at := &engine{}, start
			var risks map[string]*aiops.SubjectRisk
			for _, s := range c.steps {
				for ; at.Before(start.Add(s.until)); at = at.Add(30 * time.Second) {
					snap, subjects := cartWith(c.created, int32(s.desired), 0), map[string]string{}
					for i := range s.pods {
						name := string(rune('a' + i))
						snap.Pods = append(snap.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name}, Status: cluster.PodStatus{Phase: "Pending"}})
						subjects["shop/pod/"+name] = "shop/deployment/cart"
					}
					risks = map[string]*aiops.SubjectRisk{}
					e.overlayNoPods("c1", snap, subjects, risks, at)
				}
			}
			if got := risks["shop/deployment/cart"] != nil; got != c.want {
				t.Errorf("最后一轮开没开 = %v，应为 %v", got, c.want)
			}
		})
	}
}
