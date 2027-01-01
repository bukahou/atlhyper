package alertcond_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

func (w *probedWorld) confirmOutside() {
	w.t.Helper()
	if err := w.db.SLO.UpsertRouteMapping(context.Background(), &database.SLORouteMapping{ClusterID: probedCluster, Domain: probedHost, PathPrefix: "/",
		IngressName: "checkout", Namespace: "shop", ServiceKey: "shop-checkout", ServiceName: "checkout", ServicePort: 8080, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		w.t.Fatal(err)
	}
	if err := w.probes.ConfirmOutside(context.Background(), probedCluster, probedHost, true, "alice"); err != nil {
		w.t.Fatal(err)
	}
}

// 首页回 404 的接口服务：从来没「打开成功」过，但有过回应，后来连不上是真的坏了，照旧开；主控重启过也记得
func TestProbeToIncident_AnsweredThenUnreachable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		w := newProbedWorld(t, &probedAgent{since: start, answer: func(at time.Time) int {
			if at.Sub(start) < time.Hour {
				return 404
			}
			return 0
		}})
		w.run(50 * time.Minute)
		w.upgrade()
		w.run(40 * time.Minute)
		w.unreachable()
	})
}

// 换了路由器之后从里面打不开了：先照旧开一起；有人从外面试过、确认打得开之后，这一起自己收尾，以后不再开
func TestProbeToIncident_ConfirmedOutside(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		w := newProbedWorld(t, &probedAgent{since: start, answer: func(at time.Time) int {
			if at.Sub(start) < time.Hour {
				return 200
			}
			return 0
		}})
		w.run(80 * time.Minute)
		w.unreachable()
		w.confirmOutside()
		w.run(3 * time.Hour)
		list := w.incidents()
		if len(list) != 1 || list[0].State == aiops.StateIncident || list[0].State == aiops.StateWarning {
			t.Fatalf("确认之后应当收尾、不再开新的：%+v", list)
		}
	})
}
