package grouping

import (
	"testing"
	"time"
)

// 源头早就开着时，另给出与它前后脚坏的上游：几层里取最上的那个；源头刚坏不久、或前后脚的只有它自己时没有
func TestGroup_Near(t *testing.T) {
	graph := testGraph([3]string{"shop/service/gw", "shop/service/cart", "calls"}, [3]string{"shop/service/cart", "shop/service/orders", "calls"},
		[3]string{"shop/service/orders", "shop/service/db", "calls"})
	at := func(id string, after time.Duration) Candidate {
		return cand(id, "shop/service/"+id, after, 0.6, "shop/service/"+id)
	}
	links := Group([]Candidate{at("db", 0), at("orders", 3*time.Hour), at("cart", 3*time.Hour+time.Minute), at("gw", 3*time.Hour+2*time.Minute)}, graph)
	for id, want := range map[string]string{"orders": "", "cart": "orders", "gw": "orders"} {
		if got := links[id]; got.RootIncidentID != "db" || got.NearIncidentID != want {
			t.Errorf("%s 归到 %q、近处的 %q，要 db、%q", id, got.RootIncidentID, got.NearIncidentID, want)
		}
	}
	// orders 早就跟着源头开着、三小时后才真的坏：cart 是跟着它坏的
	worse := at("orders", 2*time.Minute)
	worse.WorsenedAt = at("", 3*time.Hour).StartedAt
	links = Group([]Candidate{at("db", 0), worse, at("cart", 3*time.Hour+time.Minute)}, graph)
	if got := links["cart"]; got.RootIncidentID != "db" || got.NearIncidentID != "orders" {
		t.Errorf("近处的上游按变坏的时刻算: %+v", got)
	}
	links = Group([]Candidate{at("db", 0), at("orders", 5*time.Minute), at("cart", 14*time.Minute)}, graph)
	if got := links["cart"]; got.RootIncidentID != "db" || got.NearIncidentID != "" {
		t.Errorf("一刻钟之内坏的不另给近处的: %+v", got)
	}
}
