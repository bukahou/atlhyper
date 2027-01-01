package serviceidentity

import (
	"strings"
	"unicode"

	"AtlHyper/model_v3/apm"
)

// baseName 去掉环境结尾的名字：同一个服务在几个环境里是同一个，颜色按它记
func baseName(s Seen) string {
	if base := apm.TrimEnv(s.Name, s.Environment, groupOf(s)); base != "" {
		return base
	}
	return s.Name
}

// prefixOf 一个应用里要去掉的开头：大家都有的那几截；没有都有的，用应用名（只有带着它的才去）。
// 只有一个服务时不去
func prefixOf(app string, bases []string) string {
	if len(bases) < 2 {
		return ""
	}
	common := segmentEnds(bases[0])
	for _, b := range bases[1:] {
		for len(common) > 0 && !hasSegments(b, common[len(common)-1]) {
			common = common[:len(common)-1]
		}
	}
	if len(common) > 0 {
		return common[len(common)-1]
	}
	return app
}

// segmentEnds 从头起到每一截末尾的几段（a-b-c → a、a-b、a-b-c）
func segmentEnds(name string) []string {
	var out []string
	for i, r := range name {
		if strings.ContainsRune(separators, r) && i > 0 {
			out = append(out, name[:i])
		}
	}
	return append(out, name)
}

// hasSegments name 以 prefix 这几截开头（整截比，shopping 不算以 shop 开头）
func hasSegments(name, prefix string) bool {
	return strings.HasPrefix(name, prefix) && (len(name) == len(prefix) || strings.ContainsRune(separators, rune(name[len(prefix)])))
}

// trimPrefix 去掉开头；去完是空的时 ok 为假
func trimPrefix(base, prefix string) (short string, ok bool) {
	if prefix == "" || !hasSegments(base, prefix) {
		return base, true
	}
	short = strings.TrimLeft(base[len(prefix):], separators)
	return short, short != ""
}

// initialOf 图标里的字：第一个字母、数字或汉字，拉丁字母大写
func initialOf(name string) string {
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return string(unicode.ToUpper(r))
		}
	}
	return "?"
}
