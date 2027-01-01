package resources

import (
	"AtlHyper/atlhyper_master/middleware/middlewarehealth"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// searchMiddleware 认得出的数据库与缓存，按名字、种类都找得到；颜色与清单同一次判断。只从链路里看到的没有名字，不在里面
func searchMiddleware(snap *cluster.ClusterSnapshot, add func(string, model.SearchHit)) {
	if snap.Middleware == nil {
		return
	}
	for i := range snap.Middleware.Systems {
		one := middlewarehealth.Judge(&snap.Middleware.Systems[i])
		hit := model.SearchHit{Kind: model.SearchMiddleware, Entity: model.SearchEntity{ID: one.ID, Namespace: one.Namespace, Name: one.Name}, Label: one.Name,
			Subtitle: subtitle("middleware", "kind", one.KindLabel, "namespace", one.Namespace)}
		if one.Status.Tone == model.ToneWarn || one.Status.Tone == model.ToneCrit {
			hit.Tone = string(one.Status.Tone)
		}
		add(one.Name, hit)
		add(one.Kind, hit)
	}
}
