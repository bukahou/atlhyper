package model

import "sort"

// ServiceFacets 列表顶上的筛选标签与个数
type ServiceFacets struct {
	// Namespaces 只数所选环境里的行（没选环境时数全部）
	Namespaces []NamespaceFacet `json:"namespaces"`
	// Environments 全部行按环境数（name 为空串 = 未标环境），按个数从多到少、同数按名字，未标环境排最后
	Environments []EnvironmentFacet `json:"environments"`
}

// EnvironmentFacet 一个环境里有几行服务
type EnvironmentFacet struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// EnvironmentFacetsOf 各环境几个：按个数从多到少、同数按名字，未标环境（空串）排最后
func EnvironmentFacetsOf(count map[string]int) []EnvironmentFacet {
	out := make([]EnvironmentFacet, 0, len(count))
	for name, n := range count {
		out = append(out, EnvironmentFacet{Name: name, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Name == "") != (b.Name == "") {
			return b.Name == ""
		}
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Name < b.Name
	})
	return out
}

// NamespaceFacet 一个命名空间里有几个服务
type NamespaceFacet struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}
