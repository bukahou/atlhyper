package atlhyper_master_v2

import (
	"testing"
	"time"
)

// playCordoned 封锁 node-3、赶走 Pod、三分钟后断开，之后按 then 来；返回以它为主体的几起
func playCordoned(t *testing.T, name string, then func(p *detectionPlay, n *sceneNode)) (nodes []*openedIncident, out detectionOutcome, lost time.Time) {
	t.Helper()
	out = playDetection(t, detectionScenario{name: name, play: func(p *detectionPlay) {
		n := p.w.node("node-3")
		n.cordoned = true
		p.live(time.Minute)
		p.w.drain("node-3", time.Now())
		p.live(2 * time.Minute)
		n.lostAt = time.Now()
		lost = n.lostAt.Add(nodeGrace) // K8s 标成不就绪的时刻
		then(p, n)
	}})
	for _, inc := range out.incidents {
		if inc.subject == "_cluster/node/node-3" {
			nodes = append(nodes, inc)
		}
	}
	return nodes, out, lost
}

// 封锁着断开的节点先按计划内的中断记，满十五分钟还没回来转成正常故障，从那时起才通知
func TestCordonedNode_NotBackBecomesFault(t *testing.T) {
	nodes, out, lost := playCordoned(t, "封锁着断开，一直没回来", func(p *detectionPlay, _ *sceneNode) { p.live(25 * time.Minute) })
	if len(nodes) != 1 || !nodes[0].expected {
		t.Fatalf("应先按计划内的中断开一起，得 %+v", nodes)
	}
	if after := nodes[0].overdue.Sub(lost); after < 15*time.Minute || after > 16*time.Minute {
		t.Errorf("断开 %v 时转成正常故障，应在满十五分钟时", after)
	}
	if len(out.told) == 0 || out.told[0].at.Before(nodes[0].overdue) {
		t.Errorf("转成正常故障之后才通知，得 %+v", out.told)
	}
}

// 没封锁、维护途中主控重启、解封之后又断：各按各的算
func TestCordonedNode_RestartAndSecondOutage(t *testing.T) {
	nodes, out, _ := playCordoned(t, "封锁着断开，主控重启", func(p *detectionPlay, n *sceneNode) {
		p.live(4 * time.Minute)
		p.restart(time.Minute)
		p.live(time.Minute)
		n.lostAt, n.readySince = time.Time{}, time.Now()
		p.live(time.Minute)
		n.cordoned = false
		p.live(20 * time.Minute)
	})
	if len(nodes) != 1 || !nodes[0].expected || !nodes[0].overdue.IsZero() || len(out.told) != 0 {
		t.Errorf("主控重启之后照旧算计划内、不通知，得 %+v，通知 %+v", nodes, out.told)
	}

	nodes, out, _ = playCordoned(t, "维护完又断一次", func(p *detectionPlay, n *sceneNode) {
		p.live(4 * time.Minute)
		n.lostAt, n.readySince = time.Time{}, time.Now()
		n.cordoned = false
		p.live(20 * time.Minute)
		n.lostAt = time.Now()
		p.live(12 * time.Minute)
	})
	if len(nodes) != 2 || !nodes[0].expected || nodes[1].expected || len(out.told) == 0 {
		t.Errorf("第二次没封锁：另开一起正常故障并通知，得 %d 起，通知 %d 条", len(nodes), len(out.told))
	}
}
