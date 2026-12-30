package apm

import (
	"regexp"
	"slices"
	"strings"
)

// 页面按「正式、开发……」选环境，不按环境名一个个选：production 与 prod 是同一组，没有写环境的服务按命名空间的结尾认。
// 环境归哪一组只在这里定；Station 的查询条件（EnvGroupPattern）也从这里取。

// EnvGroupProduction 正式环境那一组
const EnvGroupProduction = "production"

// envFamilies 一组环境的几种写法，第一个是这一组的键
var envFamilies = [][]string{
	{EnvGroupProduction, "prod", "prd", "live"},
	{"dev", "develop", "development"},
	{"test", "testing", "qa"},
	{"staging", "stage", "stg", "uat", "preprod"},
	{"next"},
	{"preview"},
	{"canary"},
	{"sandbox"},
}

// EnvGroupOf 一个服务属于哪一组：写了环境的按环境名（不分大小写；不认识的名字自己是一组），
// 没写的看命名空间的结尾带不带 dev、test 这类词，不带的算正式
func EnvGroupOf(namespace, env string) string {
	if word := strings.ToLower(strings.TrimSpace(env)); word != "" {
		if f := envFamilyOf(word); f != nil {
			return f[0]
		}
		return word
	}
	if _, word := cutEnvWord(namespace); word != "" {
		return envFamilyOf(word)[0]
	}
	return EnvGroupProduction
}

// TrimEnv 去掉名字结尾写的环境（geass-media-dev → geass-media）。只去 group 这一组的写法与 env 自己的写法：
// 正式环境里叫 load-test 的服务不动。整个名字就是环境时去完为空串
func TrimEnv(name, env, group string) string {
	if base, ok := cutSuffixWord(name, env); ok && env != "" {
		return base
	}
	if base, word := cutEnvWord(name); word != "" && envFamilyOf(word)[0] == group {
		return base
	}
	return name
}

// cutEnvWord 名字最后一截是认识的环境写法时拆开；不是时 word 为空串
func cutEnvWord(name string) (base, word string) {
	at := strings.LastIndexAny(name, "-_.") + 1
	word = strings.ToLower(name[at:])
	if envFamilyOf(word) == nil {
		return name, ""
	}
	return strings.TrimRight(name[:at], "-_."), word
}

func cutSuffixWord(name, word string) (string, bool) {
	at := len(name) - len(word)
	if at < 0 || !strings.EqualFold(name[at:], word) {
		return name, false
	}
	if at == 0 {
		return "", true
	}
	if !strings.ContainsRune("-_.", rune(name[at-1])) {
		return name, false
	}
	return strings.TrimRight(name[:at], "-_."), true
}

func envFamilyOf(word string) []string {
	for _, f := range envFamilies {
		if slices.Contains(f, word) {
			return f
		}
	}
	return nil
}

// EnvGroupPattern 与 EnvGroupOf 同一个判法，写成查询用的条件：环境名（小写）在 Names 里；
// 或者没写环境、命名空间（小写）对得上 Unlabeled（Negate 时是对不上）。Unlabeled 为空 = 没写环境的一律不在这一组
type EnvGroupPattern struct {
	Names     []string
	Unlabeled string
	Negate    bool
}

// EnvGroupPatternOf 一组环境的查询条件
func EnvGroupPatternOf(group string) EnvGroupPattern {
	f := envFamilyOf(group)
	switch {
	case f == nil:
		return EnvGroupPattern{Names: []string{group}}
	case group != EnvGroupProduction:
		return EnvGroupPattern{Names: f, Unlabeled: envWordPattern(f)}
	}
	var others []string
	for _, other := range envFamilies {
		if other[0] != EnvGroupProduction {
			others = append(others, other...)
		}
	}
	return EnvGroupPattern{Names: f, Unlabeled: envWordPattern(others), Negate: true}
}

func envWordPattern(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = regexp.QuoteMeta(w)
	}
	return "(^|[-_.])(" + strings.Join(quoted, "|") + ")$"
}

// ValidEnvGroup 接口参数里的一组：EnvGroupOf 给得出的写法（小写、去掉首尾空白），长度与环境名同一个上限
func ValidEnvGroup(group string) bool {
	return group != "" && len(group) <= maxEnvGroupLen && group == strings.ToLower(strings.TrimSpace(group)) &&
		(envFamilyOf(group) == nil || envFamilyOf(group)[0] == group)
}

const maxEnvGroupLen = 128
