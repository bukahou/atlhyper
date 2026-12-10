package changes

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

func hpaFor(target string, lastScale *time.Time) cluster.HorizontalPodAutoscaler {
	return cluster.HorizontalPodAutoscaler{Namespace: "shop", Name: target + "-hpa", TargetKind: "Deployment", TargetName: target,
		MinReplicas: 2, MaxReplicas: 8, LastScaleTime: lastScale}
}

func at(d time.Duration) *time.Time { v := t0.Add(d); return &v }

// 副本数变了是谁调的：HPA 记下的上次调整时间落在前后两份快照之间（两头各放 30 秒）算 HPA；
// 归 HPA 管但时间不在里面算手动并带上 HPA 的名字；不归 HPA 管算手动；那一轮没采到 HPA 记不知道
func TestRecorder_ScaledBy(t *testing.T) {
	// feed 里第 i 份快照的时刻是 t0 + 10i 秒：前一份 t0、这一份 t0+10s
	cases := []struct {
		name string
		hpas []cluster.HorizontalPodAutoscaler
		// stale 第二份快照里 HPA 这一类没采到
		stale bool
		want  string
	}{
		{"不归 HPA 管", []cluster.HorizontalPodAutoscaler{}, false, `{"replicas":{"from":3,"to":5},"scaledBy":"manual"}`},
		{"HPA 在两份之间调的", []cluster.HorizontalPodAutoscaler{hpaFor("checkout", at(5*time.Second))}, false, `{"hpa":"checkout-hpa","replicas":{"from":3,"to":5},"scaledBy":"hpa"}`},
		{"前一份之前 29 秒（余量内）", []cluster.HorizontalPodAutoscaler{hpaFor("checkout", at(-29*time.Second))}, false, `{"hpa":"checkout-hpa","replicas":{"from":3,"to":5},"scaledBy":"hpa"}`},
		{"这一份之后 29 秒（余量内）", []cluster.HorizontalPodAutoscaler{hpaFor("checkout", at(39*time.Second))}, false, `{"hpa":"checkout-hpa","replicas":{"from":3,"to":5},"scaledBy":"hpa"}`},
		{"前一份之前 31 秒：手动", []cluster.HorizontalPodAutoscaler{hpaFor("checkout", at(-31*time.Second))}, false, `{"hpa":"checkout-hpa","replicas":{"from":3,"to":5},"scaledBy":"manual"}`},
		{"这一份之后 41 秒：手动", []cluster.HorizontalPodAutoscaler{hpaFor("checkout", at(41*time.Second))}, false, `{"hpa":"checkout-hpa","replicas":{"from":3,"to":5},"scaledBy":"manual"}`},
		{"归 HPA 管、从没调过：手动", []cluster.HorizontalPodAutoscaler{hpaFor("checkout", nil)}, false, `{"hpa":"checkout-hpa","replicas":{"from":3,"to":5},"scaledBy":"manual"}`},
		{"HPA 管的是别的对象", []cluster.HorizontalPodAutoscaler{hpaFor("cart", at(5*time.Second))}, false, `{"replicas":{"from":3,"to":5},"scaledBy":"manual"}`},
		{"这一轮没采到 HPA", []cluster.HorizontalPodAutoscaler{hpaFor("checkout", at(5*time.Second))}, true, `{"replicas":{"from":3,"to":5},"scaledBy":"unknown"}`},
		{"旧版 Agent 不带 hpas", nil, false, `{"replicas":{"from":3,"to":5},"scaledBy":"unknown"}`},
	}
	for _, c := range cases {
		second := &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 5)}, HPAs: c.hpas}
		if c.stale {
			second.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindHPAs}}
		}
		rounds := feed(t,
			&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 3)}, HPAs: c.hpas},
			second,
		)
		if len(rounds[1]) != 1 || rounds[1][0] != "scale shop/deployment/checkout "+c.want {
			t.Errorf("%s：%v", c.name, rounds[1])
		}
	}
}

// 工作负载那一类有几轮没采到（沿用旧状态）时，起点按最后一次真正看到它的那份快照算
func TestRecorder_ScaledByAfterStaleWorkloads(t *testing.T) {
	hpas := []cluster.HorizontalPodAutoscaler{hpaFor("checkout", at(12*time.Second))} // 落在第一份（t0）与第三份（t0+20s）之间，不在第二份（t0+10s）之前
	rounds := feed(t,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 3)}, HPAs: []cluster.HorizontalPodAutoscaler{}},
		&cluster.ClusterSnapshot{StaleKinds: []cluster.StaleKind{{Kind: "deployments"}}, HPAs: []cluster.HorizontalPodAutoscaler{}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 5)}, HPAs: hpas},
	)
	expectRound(t, rounds[2], `scale shop/deployment/checkout {"hpa":"checkout-hpa","replicas":{"from":3,"to":5},"scaledBy":"hpa"}`)

	// 起点若错用上一份快照（t0+10s）的时刻，t0-25s 就落在余量外；按最后一次真正看到（t0）算在余量内
	hpas = []cluster.HorizontalPodAutoscaler{hpaFor("checkout", at(-25*time.Second))}
	rounds = feed(t,
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 3)}, HPAs: []cluster.HorizontalPodAutoscaler{}},
		&cluster.ClusterSnapshot{StaleKinds: []cluster.StaleKind{{Kind: "deployments"}}, HPAs: []cluster.HorizontalPodAutoscaler{}},
		&cluster.ClusterSnapshot{Deployments: []cluster.Deployment{deployment("checkout", "v1", 5)}, HPAs: hpas},
	)
	expectRound(t, rounds[2], `scale shop/deployment/checkout {"hpa":"checkout-hpa","replicas":{"from":3,"to":5},"scaledBy":"hpa"}`)
}
