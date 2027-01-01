package conformance

// unrecognized.go 送来的名字里认不出的那些

import (
	"sort"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

var (
	known      = knownNames()
	deprecated = setOf(apm.DeprecatedAttrNames)
	namespaces = setOf(apm.SemconvNamespaces)
)

// knownNames 对照表里的全部名字（现行名与旧名）与异常属性：这些都认得
func knownNames() keySet {
	s := keySet{}
	for _, a := range apm.SpanAttrs() {
		for _, n := range a.Names() {
			s[n] = true
		}
	}
	for _, a := range apm.ResourceAttrs() {
		for _, n := range a.Names() {
			s[n] = true
		}
	}
	return s
}

// unrecognized 资源属性与段属性里对照表外的旧名、不在约定命名空间里的名字，加上类型不对的指标；按名字排
func unrecognized(res, spans keySet, mismatches []apm.ConformanceMetric) []model.ConformanceName {
	out := []model.ConformanceName{}
	seen := keySet{}
	for _, set := range []keySet{res, spans} {
		for n := range set {
			if seen[n] || known[n] {
				continue
			}
			seen[n] = true
			switch {
			case deprecated[n]:
				out = append(out, model.ConformanceName{Name: n, Reason: reasonDeprecated})
			case !namespaces[apm.AttrNamespaceOf(n)]:
				out = append(out, model.ConformanceName{Name: n, Reason: reasonCustom})
			}
		}
	}
	for _, m := range mismatches {
		out = append(out, model.ConformanceName{Name: m.Name, Reason: reasonTypeMismatch})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Reason < out[j].Reason
	})
	return out
}

func uniqSorted(in []string) []string {
	s := setOf(in)
	out := make([]string, 0, len(s))
	for k := range s {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func uniqKeepOrder(in []string) []string {
	out := make([]string, 0, len(in))
	seen := keySet{}
	for _, k := range in {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}
