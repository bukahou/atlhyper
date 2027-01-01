package serviceidentity

import (
	"cmp"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// ColorKey 一种颜色记在谁名下：哪个应用里、去掉环境结尾叫什么的服务
type ColorKey struct{ App, Service string }

// named 认好应用、去掉环境结尾的一个服务
type named struct {
	Seen
	app  appRef
	base string
}

func nameAll(all []Seen) []named {
	apps := newAppIndex(all)
	out := make([]named, len(all))
	for i, s := range all {
		out[i] = named{Seen: s, app: apps.of(s), base: baseName(s)}
	}
	return out
}

func (n named) colorKey() ColorKey { return ColorKey{App: n.app.key(), Service: n.base} }

// tracedBases 每个应用里有链路数据的服务（去掉环境结尾、去重）
func tracedBases(all []named) map[appRef][]string {
	out := map[appRef][]string{}
	for _, n := range all {
		if n.Traced && !slices.Contains(out[n.app], n.base) {
			out[n.app] = append(out[n.app], n.base)
		}
	}
	return out
}

// Identities 每个服务的身份，与 all 同序；colors 是记下的颜色
func Identities(all []Seen, colors map[ColorKey]int) []model.ServiceIdentityView {
	services := nameAll(all)
	bases := tracedBases(services)
	prefixes := map[appRef]string{}
	for app, b := range bases {
		prefixes[app] = prefixOf(app.name, b)
	}
	out := make([]model.ServiceIdentityView, len(services))
	for i, n := range services {
		short, ok := trimPrefix(n.base, prefixes[n.app])
		if !ok {
			short = n.Name
		}
		out[i] = model.ServiceIdentityView{
			Namespace: n.Namespace, Name: n.Name, Environment: n.Environment, App: n.app.name, Outside: n.app.outside, Short: short,
			EnvGroup: groupOf(n.Seen), Unlabeled: n.Traced && n.Environment == "",
		}
		// 别的环境里有链路数据的同一个服务，在这里只有日志时也是同一种颜色
		if len(bases[n.app]) > 1 && slices.Contains(bases[n.app], n.base) {
			out[i].Color = colors[n.colorKey()]
		}
	}
	fullNamesWhereSame(services, out)
	markShared(out)
	for i := range out {
		out[i].Initial = initialOf(out[i].Short)
	}
	return out
}

// place 短名字要分得开的范围：一个应用在一组环境里
type place struct {
	app      string
	outside  bool
	envGroup string
}

func placeOf(v model.ServiceIdentityView) place {
	return place{app: v.App, outside: v.Outside, envGroup: v.EnvGroup}
}

// fullNamesWhereSame 同一个应用、同一组环境里，两个不同的服务去完一样时都用完整名字
func fullNamesWhereSame(services []named, out []model.ServiceIdentityView) {
	type key struct {
		place
		short string
	}
	names := map[key]map[string]bool{}
	for i, v := range out {
		k := key{placeOf(v), v.Short}
		if names[k] == nil {
			names[k] = map[string]bool{}
		}
		names[k][services[i].base] = true
	}
	for i, v := range out {
		if len(names[key{placeOf(v), v.Short}]) > 1 {
			out[i].Short = v.Name
		}
	}
}

// markShared 同一组环境里，几个应用都有这个短名字
func markShared(out []model.ServiceIdentityView) {
	type key struct{ envGroup, short string }
	apps := map[key]map[place]bool{}
	for _, v := range out {
		k := key{v.EnvGroup, v.Short}
		if apps[k] == nil {
			apps[k] = map[place]bool{}
		}
		apps[k][placeOf(v)] = true
	}
	for i, v := range out {
		out[i].Shared = v.App != "" && len(apps[key{v.EnvGroup, v.Short}]) > 1
	}
}

// EnvironmentGroups 见过的环境：正式的在最前，其余服务多的在前；只看有链路数据的服务
func EnvironmentGroups(all []Seen) []model.EnvironmentGroupView {
	at := map[string]int{}
	out := []model.EnvironmentGroupView{}
	for _, s := range all {
		if !s.Traced {
			continue
		}
		g := groupOf(s)
		i, ok := at[g]
		if !ok {
			i = len(out)
			at[g] = i
			out = append(out, model.EnvironmentGroupView{Group: g, Names: []string{}})
		}
		out[i].Services++
		if !slices.Contains(out[i].Names, s.Environment) {
			out[i].Names = append(out[i].Names, s.Environment)
		}
	}
	for i := range out {
		slices.Sort(out[i].Names)
	}
	slices.SortFunc(out, func(a, b model.EnvironmentGroupView) int {
		if pa, pb := a.Group == apm.EnvGroupProduction, b.Group == apm.EnvGroupProduction; pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.Services, a.Services), cmp.Compare(a.Group, b.Group))
	})
	return out
}

// Directory 一个集群的服务清单（没有链路数据的也在里面：K8s Service、没有 Service 的工作负载 —— 日志页上会见到它们）与环境
func Directory(snap *cluster.ClusterSnapshot, colors map[ColorKey]int) *model.ServiceDirectoryView {
	out := &model.ServiceDirectoryView{Services: []model.ServiceIdentityView{}, Environments: []model.EnvironmentGroupView{}, Production: apm.EnvGroupProduction}
	if snap == nil {
		return out
	}
	traced := SeenIn(snap)
	untraced, alias := k8sServices(snap, traced)
	untraced = append(untraced, workloadsWithoutService(snap, traced, untraced)...)
	out.Environments = EnvironmentGroups(traced)
	out.Services = append(out.Services, Identities(append(slices.Clone(traced), untraced...), colors)...)
	for i, s := range untraced {
		if id, ok := alias[s]; ok {
			sameAs(&out.Services[len(traced)+i], out.Services[:len(traced)], id)
		}
	}
	return out
}

// sameAs 这个 K8s Service 在链路里另有名字：短名字、颜色、环境都照链路里的那个
func sameAs(v *model.ServiceIdentityView, traced []model.ServiceIdentityView, id serviceresolve.TracedIdentity) {
	for _, t := range traced {
		if t.Namespace == id.Namespace && t.Name == id.Name && (id.Env == "" || t.Environment == id.Env) {
			namespace, name := v.Namespace, v.Name
			*v = t
			v.Namespace, v.Name = namespace, name
			return
		}
	}
}
