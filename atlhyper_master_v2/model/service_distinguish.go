package model

// 同名服务在页面上怎么分开（ServiceRow.DistinguishBy、ServiceMapNode.DistinguishBy）：名字只有一个时为空串（不多标）；
// 与它同名的几个里只有它是这个环境 → 标环境；否则只有它在这个命名空间 → 标命名空间；都分不开 → 两样都标
const (
	DistinguishNone        = ""
	DistinguishEnvironment = "environment"
	DistinguishNamespace   = "namespace"
	DistinguishBoth        = "both"
)

// ServiceIdentity 判同名时要的三项
type ServiceIdentity struct {
	Name, Namespace, Environment string
}

// DistinguishSameNames 每一项要怎么与同名的分开（同序）；名字为空的不标
func DistinguishSameNames(ids []ServiceIdentity) []string {
	byName := map[string][]int{}
	for i, id := range ids {
		if id.Name != "" {
			byName[id.Name] = append(byName[id.Name], i)
		}
	}
	out := make([]string, len(ids))
	for _, idx := range byName {
		if len(idx) < 2 {
			continue
		}
		for _, i := range idx {
			envUnique, nsUnique := true, true
			for _, j := range idx {
				if j == i {
					continue
				}
				if ids[j].Environment == ids[i].Environment {
					envUnique = false
				}
				if ids[j].Namespace == ids[i].Namespace {
					nsUnique = false
				}
			}
			switch {
			case envUnique:
				out[i] = DistinguishEnvironment
			case nsUnique:
				out[i] = DistinguishNamespace
			default:
				out[i] = DistinguishBoth
			}
		}
	}
	return out
}
