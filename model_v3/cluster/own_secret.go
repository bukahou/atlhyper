package cluster

import (
	"slices"
	"strings"

	"AtlHyper/model_v3/owncred"
)

// AtlHyper 自己的凭据在集群里放在哪：哪个 Pod 是它自己的、哪些 Secret 与 ConfigMap 的内容谁都不给看。
// 主控按快照判（下发之前、页面上写明），Station 读之前按现场再判一次，用的是这里同一个函数。

// 没有 Pod 直接引用、但和自己的 Pod 在一起时也算的两种 Secret
const (
	secretTypeHelmRelease         = "helm.sh/release.v1"                  // Helm 的发布记录：装的整份清单
	secretTypeServiceAccountToken = "kubernetes.io/service-account-token" // 服务账号的令牌
)

// envRefSecret 环境变量单项引用 Secret 时 ValueFrom 的写法：secret:<名字>
const envRefSecret = "secret:"

// EnvKeys 一个命名空间里某个 ConfigMap / Secret（kind 是 EnvFromConfigMap / EnvFromSecret）有哪些键；读不到时报错
type EnvKeys func(kind, name string) ([]string, error)

// OwnScope 判断一个 Secret、一个工作负载是不是 AtlHyper 自己的要看的东西，都是它所在命名空间里的
type OwnScope struct {
	// StationNamespace Station 所在的命名空间；不知道、不在集群里跑时为空
	StationNamespace string
	Pods             []Pod
	Keys             EnvKeys
}

// IsOwnSecret 这个 Secret 的内容是不是谁都不给看：
//
//   - 里面的键就是 AtlHyper 的凭据变量（换了名字的旧副本、同一集群里另一套 AtlHyper 的也认得出）
//   - AtlHyper 自己的 Pod 引用着它：环境变量、整份引入、卷、拉镜像
//   - 和 AtlHyper 自己的 Pod 在一个命名空间里的 Helm 发布记录与服务账号令牌
//   - 在 Station 自己的命名空间里，却一个自己的 Pod 都认不出来：说明认的办法在这里不管用，整个命名空间都不给看
//
// 要读的键读不到时返回错误，调用方按不给看处理
func IsOwnSecret(s *Secret, scope OwnScope) (bool, error) {
	if slices.ContainsFunc(s.DataKeys, owncred.IsVariable) {
		return true, nil
	}
	ownNamespace := scope.StationNamespace != "" && scope.StationNamespace == s.Namespace
	byNamespace := ownNamespace || s.Type == secretTypeHelmRelease || s.Type == secretTypeServiceAccountToken
	anyOwn := false
	for i := range scope.Pods {
		p := &scope.Pods[i]
		if p.Summary.Namespace != s.Namespace {
			continue
		}
		refers := p.refersToSecret(s.Name)
		if !refers && !byNamespace {
			continue
		}
		own, err := p.isOwn(scope.Keys)
		if err != nil {
			return true, err
		}
		if own && (refers || s.Type == secretTypeHelmRelease || s.Type == secretTypeServiceAccountToken) {
			return true, nil
		}
		anyOwn = anyOwn || own
	}
	return ownNamespace && !anyOwn, nil
}

// isOwn 这个 Pod 是不是 AtlHyper 自己的（主控或 Station）：它的容器从环境变量读 AtlHyper 的凭据
func (p *Pod) isOwn(keys EnvKeys) (bool, error) { return p.reads(owncred.IsVariable, keys) }

// reads 这个 Pod 的容器有没有从环境变量读这样的名字：单项写着的，与整份引入的 ConfigMap / Secret 里的
func (p *Pod) reads(match func(name string) bool, keys EnvKeys) (bool, error) {
	for c := range p.allContainers {
		if slices.ContainsFunc(c.Envs, func(e EnvVar) bool { return match(e.Name) }) {
			return true, nil
		}
	}
	for c := range p.allContainers {
		for _, src := range c.EnvFrom {
			names, err := keys(src.Kind, src.Name)
			if err != nil {
				return false, err
			}
			if slices.ContainsFunc(names, func(k string) bool { return match(src.Prefix + k) }) {
				return true, nil
			}
		}
	}
	return false, nil
}

// refersToSecret 这个 Pod 有没有引用这个 Secret：环境变量、整份引入、卷、拉镜像
func (p *Pod) refersToSecret(name string) bool {
	if slices.Contains(p.Spec.ImagePullSecrets, name) {
		return true
	}
	for _, v := range p.Volumes {
		if v.Type == VolumeTypeSecret && v.Source == name || slices.Contains(v.Secrets, name) {
			return true
		}
	}
	for c := range p.allContainers {
		for _, e := range c.Envs {
			if ref, ok := strings.CutPrefix(e.ValueFrom, envRefSecret); ok && ref == name {
				return true
			}
		}
		for _, src := range c.EnvFrom {
			if src.Kind == EnvFromSecret && src.Name == name {
				return true
			}
		}
	}
	return false
}

func (p *Pod) allContainers(yield func(*PodContainerDetail) bool) {
	for _, list := range [][]PodContainerDetail{p.Containers, p.InitContainers} {
		for i := range list {
			if !yield(&list[i]) {
				return
			}
		}
	}
}

// OwnSecret 按快照判断：快照里这个 Secret 的内容是不是谁都不给看（IsOwnSecret）
func (s *ClusterSnapshot) OwnSecret(secret *Secret) bool {
	own, err := IsOwnSecret(secret, OwnScope{StationNamespace: s.AgentNamespace, Pods: s.Pods, Keys: s.envKeysIn(secret.Namespace)})
	return own || err != nil
}

// envKeysIn 快照里这个命名空间的 ConfigMap / Secret 有哪些键；不在快照里（没建、引用写了可选）的没有键
func (s *ClusterSnapshot) envKeysIn(namespace string) EnvKeys {
	return func(kind, name string) ([]string, error) {
		if kind == EnvFromSecret {
			if x := s.FindSecret(namespace, name); x != nil {
				return x.DataKeys, nil
			}
		} else if x := s.FindConfigMap(namespace, name); x != nil {
			return x.DataKeys, nil
		}
		return nil, nil
	}
}

// FindSecret 快照里的一个 Secret；没有时为 nil
func (s *ClusterSnapshot) FindSecret(namespace, name string) *Secret {
	for i := range s.Secrets {
		if x := &s.Secrets[i]; x.Namespace == namespace && x.Name == name {
			return x
		}
	}
	return nil
}

// FindConfigMap 快照里的一个 ConfigMap；没有时为 nil
func (s *ClusterSnapshot) FindConfigMap(namespace, name string) *ConfigMap {
	for i := range s.ConfigMaps {
		if x := &s.ConfigMaps[i]; x.Namespace == namespace && x.Name == name {
			return x
		}
	}
	return nil
}

// HoldsOwnCredentials 这个 ConfigMap 里有没有 AtlHyper 自己的凭据（按键名；报了大小的空值不算）。值只有读的时候才看得到，
// 地址里直接写了密码的由 ValuesHoldOwnCredentials 判
func (c *ConfigMap) HoldsOwnCredentials() bool {
	return slices.ContainsFunc(c.DataKeys, func(k string) bool {
		size, known := c.KeySizes[k]
		return owncred.IsVariable(k) && (!known || size > 0)
	})
}

// ValuesHoldOwnCredentials 读出来的键值里有没有 AtlHyper 自己的凭据
func ValuesHoldOwnCredentials(values map[string]string) bool {
	for k, v := range values {
		if owncred.IsValue(k, v) {
			return true
		}
	}
	return false
}

// HideOwnCredentials 就地去掉快照里环境变量上写着的 AtlHyper 自己的凭据，标 Withheld。
// Station 上报之前、主控收下之后各做一次：不依赖上报方已经做过
func (s *ClusterSnapshot) HideOwnCredentials() {
	if s == nil {
		return
	}
	for i := range s.Pods {
		s.Pods[i].HideOwnCredentials()
	}
	for t := range s.podTemplates {
		t.HideOwnCredentials()
	}
}

func (s *ClusterSnapshot) podTemplates(yield func(*PodTemplate) bool) {
	for i := range s.Deployments {
		if !yield(&s.Deployments[i].Template) {
			return
		}
	}
	for i := range s.StatefulSets {
		if !yield(&s.StatefulSets[i].Template) {
			return
		}
	}
	for i := range s.DaemonSets {
		if !yield(&s.DaemonSets[i].Template) {
			return
		}
	}
	for i := range s.Jobs {
		if !yield(&s.Jobs[i].Template) {
			return
		}
	}
	for i := range s.CronJobs {
		if !yield(&s.CronJobs[i].Template) {
			return
		}
	}
}

// HideOwnCredentials 见 ClusterSnapshot.HideOwnCredentials
func (p *Pod) HideOwnCredentials() {
	var envs [][]EnvVar
	for c := range p.allContainers {
		envs = append(envs, c.Envs)
	}
	hideOwnValues(envs)
}

// HideOwnCredentials 见 ClusterSnapshot.HideOwnCredentials
func (t *PodTemplate) HideOwnCredentials() {
	var envs [][]EnvVar
	for _, list := range [][]ContainerDetail{t.Containers, t.Sidecars} {
		for i := range list {
			envs = append(envs, list[i].Envs)
		}
	}
	hideOwnValues(envs)
}

// hideOwnValues 一个 Pod 各容器的环境变量：是 AtlHyper 自己的凭据的去掉值
func hideOwnValues(containers [][]EnvVar) {
	isCredential := owncred.IsValue
	for _, envs := range containers {
		if slices.ContainsFunc(envs, func(e EnvVar) bool { return owncred.IsVariable(e.Name) }) {
			isCredential = owncred.IsValueInOwnPod
			break
		}
	}
	for _, envs := range containers {
		for i := range envs {
			if isCredential(envs[i].Name, envs[i].Value) {
				envs[i].Value, envs[i].Withheld = "", true
			}
		}
	}
}
