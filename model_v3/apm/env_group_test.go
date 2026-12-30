package apm

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

var envGroupCases = []struct{ namespace, env, want string }{
	{"shop", "production", "production"}, {"shop", "prod", "production"}, {"shop", "PRD", "production"}, {"shop", "live", "production"},
	{"shop-dev", "dev", "dev"}, {"shop-dev", "development", "dev"}, {"shop", "stg", "staging"},
	{"shop-dev", "production", "production"}, // 写了环境的以写的为准
	{"shop-next", "next", "next"}, {"shop", "jp-blue", "jp-blue"},
	// 没有写环境的
	{"haro", "", "production"}, {"", "", "production"}, {"shop-dev", "", "dev"}, {"Shop.Staging", "", "staging"}, {"dev", "", "dev"},
	{"shop-next", "", "next"}, {"shop-prod", "", "production"}, {"devtools", "", "production"}, {"latest", "", "production"},
	{"_outside", "", "production"}, {"_outside.shop-dev", "", "dev"},
}

func TestEnvGroupOf(t *testing.T) {
	for _, c := range envGroupCases {
		if got := EnvGroupOf(c.namespace, c.env); got != c.want {
			t.Errorf("EnvGroupOf(%q, %q) = %q，want %q", c.namespace, c.env, got, c.want)
		}
	}
}

// 查询条件与 EnvGroupOf 是同一个判法：每一行恰好落在它自己那一组，不会在两组里、也不会哪一组都没有
func TestEnvGroupPattern_SameAsEnvGroupOf(t *testing.T) {
	groups := []string{}
	for _, c := range envGroupCases {
		if !slices.Contains(groups, c.want) {
			groups = append(groups, c.want)
		}
	}
	for _, c := range envGroupCases {
		for _, g := range groups {
			if got, want := patternMatches(EnvGroupPatternOf(g), c.namespace, c.env), g == c.want; got != want {
				t.Errorf("命名空间 %q 环境 %q 在 %q 这一组：%v，want %v", c.namespace, c.env, g, got, want)
			}
		}
	}
}

func patternMatches(p EnvGroupPattern, namespace, env string) bool {
	if env != "" {
		return slices.Contains(p.Names, strings.ToLower(env))
	}
	return p.Unlabeled != "" && regexp.MustCompile(p.Unlabeled).MatchString(strings.ToLower(namespace)) != p.Negate
}

func TestTrimEnv(t *testing.T) {
	for _, c := range []struct{ name, env, group, want string }{
		{"shop-media-dev", "dev", "dev", "shop-media"}, {"shop-media-dev", "development", "dev", "shop-media"}, {"shop-media-dev", "", "dev", "shop-media"},
		{"shop-prod", "production", "production", "shop"}, {"shop-blue", "blue", "blue", "shop"},
		{"load-test", "production", "production", "load-test"}, {"shop-dev", "production", "production", "shop-dev"},
		{"dev", "dev", "dev", ""}, {"mydev", "dev", "dev", "mydev"}, {"shop", "", "production", "shop"},
	} {
		if got := TrimEnv(c.name, c.env, c.group); got != c.want {
			t.Errorf("TrimEnv(%q, %q, %q) = %q，want %q", c.name, c.env, c.group, got, c.want)
		}
	}
}

func TestValidEnvGroup(t *testing.T) {
	for g, want := range map[string]bool{"production": true, "dev": true, "jp-blue": true, "": false, "prod": false, "Dev": false, " dev": false, strings.Repeat("a", 200): false} {
		if ValidEnvGroup(g) != want {
			t.Errorf("ValidEnvGroup(%.20q) = %v，want %v", g, !want, want)
		}
	}
}
