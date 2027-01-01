package query

import (
	"cmp"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// 总览的应用与服务清单的一块共用的规则：好不好、谁收外面的请求、先后

// healthOf 几个服务里最要紧的颜色，几个不正常、几个还说不准
func healthOf(tones []model.Tone) (tone model.Tone, troubled, unknown int) {
	tone = model.ToneOK
	for _, t := range tones {
		switch t {
		case model.ToneWarn, model.ToneCrit:
			troubled++
			if troubleRank(t) < troubleRank(tone) {
				tone = t
			}
		case model.ToneUnknown:
			unknown++
		}
	}
	if troubled == 0 && unknown == len(tones) {
		tone = model.ToneUnknown
	}
	return tone, troubled, unknown
}

// appMember 应用里的一个服务
type appMember struct {
	rps float64
	// called 同一个应用里有别的服务调它
	called bool
}

// receivers 收外面请求的是哪几个（第几个）：同一个应用里没有别的服务调它。互相调成一圈、一个都没有时取最忙的
func receivers(members []appMember) []int {
	var out []int
	busiest := -1
	for i, m := range members {
		if !m.called {
			out = append(out, i)
		}
		if busiest < 0 || m.rps > members[busiest].rps {
			busiest = i
		}
	}
	if len(out) == 0 && busiest >= 0 {
		return []int{busiest}
	}
	return out
}

// appRank 排先后要看的几样
type appRank struct {
	tone     model.Tone
	envGroup string
	rps      float64
	app      string
}

// compareApps 有问题的在前，正式的在前，忙的在前
func compareApps(a, b appRank) int {
	return cmp.Or(cmp.Compare(troubleRank(a.tone), troubleRank(b.tone)), cmp.Compare(notProduction(a.envGroup), notProduction(b.envGroup)), cmp.Compare(b.rps, a.rps), strings.Compare(a.app, b.app))
}

func notProduction(envGroup string) int {
	if envGroup == apm.EnvGroupProduction {
		return 0
	}
	return 1
}
