package chain

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// 受影响那一起早开立、但它的根因信号比源头晚变坏：两边按同一种时刻（信号开始变坏）比，写「晚 2 分」，起点落在它自己信号变坏那一格
func TestWithLinked_ImpactedComparedBySameMoment(t *testing.T) {
	d := detailOf("shop/pod/checkout-1", member("shop", "pod", "checkout-1"))
	d.StartedAt = t0.Add(2 * time.Minute)
	ref := aiops.IncidentLinkRef{IncidentID: "inc-b", State: aiops.StateIncident, Severity: "high", StartedAt: t0.Add(2 * time.Minute), RootCause: "shop/pod/web-01"}
	d.Impacted = []aiops.IncidentLinkRef{ref}
	signals := []aiops.MemberSignal{{EntityKey: "shop/pod/checkout-1", FirstSeen: t0.Add(4 * time.Minute), LastSeen: t0.Add(20 * time.Minute)}}
	read := func(_ context.Context, id string) ([]aiops.MemberSignal, error) {
		if id != "inc-b" {
			t.Fatalf("读了别的事件 %s", id)
		}
		return []aiops.MemberSignal{
			{EntityKey: "shop/pod/web-01", FirstSeen: t0.Add(6 * time.Minute)},
			{EntityKey: "shop/pod/other", FirstSeen: t0.Add(time.Minute)}, // 不是它的根因：不算
		}, nil
	}
	withOnsets := WithLinkedOnsets(context.Background(), d, read)
	if !d.Impacted[0].Onset.IsZero() {
		t.Fatal("不改传入的 detail")
	}
	c := linkedChain(withOnsets)
	WithLinked(context.Background(), c, withOnsets, signals, nil, nil, t0.Add(time.Hour))
	lane := c.Lanes[len(c.Lanes)-1]
	if lane.Role != model.ChainRoleImpacted || lane.DelayFromRootSeconds == nil || *lane.DelayFromRootSeconds != 120 {
		t.Fatalf("受影响一行比源头晚 120 秒：%+v delay=%v", lane, lane.DelayFromRootSeconds)
	}
	want := t0.Add(6 * time.Minute).Format(time.RFC3339)
	if lane.Linked.StartedAt == nil || *lane.Linked.StartedAt != want {
		t.Errorf("开始写它自己信号变坏的时刻 %s：%v", want, lane.Linked.StartedAt)
	}
	_, _, index := axisOf(c)
	if lane.OnsetIndex == nil || *lane.OnsetIndex != *index(t0.Add(6*time.Minute)) {
		t.Errorf("起点落在信号变坏那一格：%v", lane.OnsetIndex)
	}
}

// 对照：那一起读不到信号时不比先后、不画起点，「开始」写那一起的开始（不拿开立时刻与源头的信号时刻比）
func TestWithLinked_ImpactedWithoutSignalsNotCompared(t *testing.T) {
	d := detailOf("shop/pod/checkout-1", member("shop", "pod", "checkout-1"))
	d.Impacted = []aiops.IncidentLinkRef{{IncidentID: "inc-b", State: aiops.StateIncident, StartedAt: t0.Add(2 * time.Minute), RootCause: "shop/pod/web-01"}}
	signals := []aiops.MemberSignal{{EntityKey: "shop/pod/checkout-1", FirstSeen: t0.Add(4 * time.Minute)}}
	withOnsets := WithLinkedOnsets(context.Background(), d, func(context.Context, string) ([]aiops.MemberSignal, error) {
		return nil, errors.New("读不到")
	})
	c := linkedChain(withOnsets)
	WithLinked(context.Background(), c, withOnsets, signals, nil, nil, t0.Add(time.Hour))
	lane := c.Lanes[len(c.Lanes)-1]
	if lane.Role != model.ChainRoleImpacted || lane.DelayFromRootSeconds != nil || lane.OnsetIndex != nil {
		t.Fatalf("读不到信号：不比先后、不画起点：%+v", lane)
	}
	if want := t0.Add(2 * time.Minute).Format(time.RFC3339); *lane.Linked.StartedAt != want {
		t.Errorf("开始写那一起的开始 %s：%s", want, *lane.Linked.StartedAt)
	}
}

// 组员页最上面的源头一行同样按它根因信号变坏的时刻画起点
func TestWithLinked_LinkedRootUsesOnset(t *testing.T) {
	d := detailOf("shop/pod/web-01", member("shop", "pod", "web-01"))
	d.Root = &aiops.IncidentLinkRef{IncidentID: "inc-root", State: aiops.StateIncident, StartedAt: t0.Add(-time.Minute), RootCause: "_cluster/node/node-a"}
	withOnsets := WithLinkedOnsets(context.Background(), d, func(context.Context, string) ([]aiops.MemberSignal, error) {
		return []aiops.MemberSignal{{EntityKey: "_cluster/node/node-a", FirstSeen: t0.Add(3 * time.Minute)}}, nil
	})
	c := linkedChain(withOnsets)
	WithLinked(context.Background(), c, withOnsets, nil, nil, nil, t0.Add(time.Hour))
	top := c.Lanes[0]
	if want := t0.Add(3 * time.Minute).Format(time.RFC3339); top.Role != model.ChainRoleLinkedRoot || *top.Linked.StartedAt != want {
		t.Errorf("源头一行的开始 = %v，want %s", top.Linked.StartedAt, want)
	}
}
