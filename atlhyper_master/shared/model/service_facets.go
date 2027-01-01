package model

import "sort"

// ServiceFacets 列表顶上的筛选标签与个数
type ServiceFacets struct {
	// Namespaces 只数所选环境里的行（没选环境时数全部）
	Namespaces []NamespaceFacet `json:"namespaces"`
	// Environments 全部行按环境数（name 为空串 = 未标环境），按个数从多到少、同数按名字，未标环境排最后
	Environments []EnvironmentFacet `json:"environments"`
	// Health 列出来的行里几个正常、几个不正常、几个还说不准（服务页、总览各处写的个数都是它）
	Health ServiceHealth `json:"health"`
}

// ServiceHealth 几个服务正常、不正常、还说不准（还没有它的风险数据：刚看到不久、刚改名）
type ServiceHealth struct {
	OK      int `json:"ok"`
	Bad     int `json:"bad"`
	Unknown int `json:"unknown"`
}

// ServiceHealthOf 按各行的状态数
func ServiceHealthOf(rows []ServiceRow) (h ServiceHealth) {
	for i := range rows {
		switch rows[i].Status.Tone {
		case ToneOK:
			h.OK++
		case ToneWarn, ToneCrit:
			h.Bad++
		default:
			h.Unknown++
		}
	}
	return h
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
