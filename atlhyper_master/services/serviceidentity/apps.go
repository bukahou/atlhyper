// Package serviceidentity 服务的「身份」：是哪个应用、短名字、第几种颜色、属于哪一组环境。
// 应用与名字的规则在 apps.go、names.go，颜色分好就记进库里（colors.go），合成给页面的一份在 directory.go
package serviceidentity

import (
	"strings"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/machine"
)

// Seen 见过的一个服务
type Seen struct {
	Namespace, Name, Environment string
	// K8sNamespace 它的 Pod 在哪个 K8s 命名空间（数据自己带的）；不知道时为空串
	K8sNamespace string
	// Traced 有链路数据；没有的（只有 K8s Service）不占颜色，也不参与认大家都有的开头
	Traced bool
	// RPS 分颜色时忙的在前
	RPS float64
}

// noApp 这些 K8s 命名空间不说明是哪个应用
var noApp = map[string]bool{"default": true}

// appRef 一个应用：集群里的与外面的机器上的同名应用是两个
type appRef struct {
	name    string
	outside bool
}

// key 记颜色用的键
func (a appRef) key() string {
	if a.outside {
		return machine.OutsideNamespaceOf(a.name)
	}
	return a.name
}

// appIndex 认应用：K8s 命名空间是一个应用时用它；同一个 K8s 命名空间里放着几个应用（服务各自写了不同的 service.namespace）、
// 或它只是环境名、default 时，用服务自己写的
type appIndex struct{ declared map[string]map[string]bool }

func newAppIndex(all []Seen) appIndex {
	x := appIndex{declared: map[string]map[string]bool{}}
	for _, s := range all {
		if s.Traced && s.K8sNamespace != "" {
			if x.declared[s.K8sNamespace] == nil {
				x.declared[s.K8sNamespace] = map[string]bool{}
			}
			x.declared[s.K8sNamespace][s.Namespace] = true
		}
	}
	return x
}

func (x appIndex) of(s Seen) appRef {
	if machine.IsOutside(s.Namespace) {
		return appRef{name: appName(machine.DeclaredNamespace(s.Namespace), s), outside: true}
	}
	first, second := s.K8sNamespace, s.Namespace
	if len(x.declared[s.K8sNamespace]) > 1 {
		first, second = second, first
	}
	if name := appName(first, s); name != "" {
		return appRef{name: name}
	}
	return appRef{name: appName(second, s)}
}

// appName 命名空间去掉环境的那一截；开头写环境的（dev-shop）只在与服务写的环境一样时去
func appName(namespace string, s Seen) string {
	if noApp[strings.ToLower(namespace)] {
		return ""
	}
	name := apm.TrimEnv(namespace, s.Environment, groupOf(s))
	if env := s.Environment; env != "" && len(name) > len(env)+1 && strings.EqualFold(name[:len(env)], env) && strings.ContainsRune(separators, rune(name[len(env)])) {
		name = strings.TrimLeft(name[len(env):], separators)
	}
	return name
}

func groupOf(s Seen) string { return apm.EnvGroupOf(s.Namespace, s.Environment) }

const separators = "-_."
