package chain

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/services/callgraph"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// 源头是一个数据库、集群外面的地址：没有库名的也对得上调用关系里那一行；外部地址的主机名不写进键
func TestWithBlamed_Lane(t *testing.T) {
	at := time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)
	build := func(b *aiops.DependencyBlame) *model.IncidentChain {
		cart := aiops.ServiceKey("shop", "cart", "prod")
		c := &model.IncidentChain{Timestamps: []string{at.Format(time.RFC3339), at.Add(time.Minute).Format(time.RFC3339)}, Window: model.ChainWindow{StepSeconds: 60},
			Lanes: []model.ChainLane{{Key: "lane-cart", Type: "service", Role: model.ChainRoleRoot, Entity: model.ChainEntity{Key: cart, Kind: "service", Name: "cart"}}}}
		redis := callgraph.Edge{Source: apm.ServiceNodeID("shop", "cart", "prod"), Target: apm.DatabaseNodeID("redis", ""), Kind: callgraph.KindDatabase}
		c.Lanes = append(c.Lanes, dependencyLane(dependencyEntity(dependencyTarget{edge: redis}), redis.Source, 2))
		WithBlamed(c, &aiops.IncidentDetail{Incident: aiops.Incident{Subject: cart, Blamed: b}})
		return c
	}
	db := &aiops.DependencyBlame{Kind: aiops.SharedDatabase, Name: "redis", Address: "cache.shop", Since: at}
	c := build(db)
	if len(c.Lanes) != 2 || c.Lanes[0].Role != model.ChainRoleRoot || c.Lanes[0].Entity.Name != "redis:" || c.Lanes[1].Role != model.ChainRoleLocalRoot {
		t.Fatalf("该把调用关系里那一行排成源头，不另补一行：%+v", c.Lanes)
	}
	if row := blamedRow(c, db, at, at.Add(time.Minute), false); row.Name != "redis@cache.shop" || row.Type != "database" || row.Lane != c.Lanes[0].Key {
		t.Errorf("「怎么传开的」那一行：%+v", row)
	}
	outside := &aiops.DependencyBlame{Kind: aiops.SharedExternal, Name: "pay.example.net", Since: at}
	c = build(outside)
	if lane := c.Lanes[0]; len(c.Lanes) != 3 || lane.Entity.Name != "pay.example.net" || strings.Contains(lane.Key+lane.Entity.Key, "pay.example.net") {
		t.Errorf("补的那一行：%+v", lane)
	}
	if row := blamedRow(c, outside, at, at.Add(time.Minute), false); row.Type != "outside" || row.Lane != c.Lanes[0].Key {
		t.Errorf("不是从外面打开我们网址的那一种：%+v", row)
	}
}
