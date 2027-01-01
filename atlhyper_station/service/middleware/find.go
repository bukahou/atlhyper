// Package middleware 集群里有哪几套中间件、各自现在怎样：从 Pod 里认，收来的数由采集器给，没有数的直接去问为什么。
package middleware

import (
	"cmp"
	"net"
	"slices"
	"strconv"
	"strings"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/middleware"
)

// found 认出来的一个实例
type found struct {
	middleware.Instance
	kind      string
	pod       middleware.PodRef
	podIPs    []string
	container string
	address   string // 主机:端口；没有在跑、没有声明端口时为空
	group     string // 属于哪一套的名字：集群标签写的，或工作负载
	answer    *middleware.RedisAnswer
	said      *middleware.DatabaseAnswer
	account   *middleware.Account // 用户给的；没有给是 nil
}

// isDatabase 没有账号什么都看不到的几种
func (one *found) isDatabase() bool {
	return one.kind == middleware.KindPostgreSQL || one.kind == middleware.KindMySQL
}

// clusterLabels Operator 给同一套的各个 Pod 写的名字。它们的 Pod 多半不归一个工作负载管，只能按这个合
var clusterLabels = []string{"pingcap.com/cluster", "cnpg.io/cluster"}

// find 从 Pod 里认。跑完的、一次性任务的不算：备份、导数据的任务用的是同一个镜像
func find(pods []cluster.Pod) []*found {
	var out []*found
	for _, pod := range pods {
		if pod.Status.Phase == "Succeeded" || pod.Status.Phase == "Failed" || pod.Summary.OwnerKind == "Job" {
			continue
		}
		for _, c := range pod.Containers {
			image := cmp.Or(c.SpecImage, c.Image)
			rule, port, ok := middleware.Identify(image, declared(c.Ports))
			if !ok {
				continue
			}
			one := &found{
				Instance:  middleware.Instance{Pod: pod.Summary.Name, Role: rule.Role, Version: middleware.VersionOf(image), MariaDB: middleware.IsMariaDB(image)},
				kind:      rule.Kind,
				pod:       middleware.PodRef{Namespace: pod.Summary.Namespace, Name: pod.Summary.Name},
				podIPs:    append(slices.Clone(pod.Status.PodIPs), pod.Status.PodIP),
				container: c.Name,
				group:     groupOf(pod),
			}
			switch {
			case pod.Status.Phase != "Running" || pod.Status.PodIP == "" || !strings.EqualFold(c.State, "running"):
				one.State = middleware.StateNotRunning
			case port == 0:
				one.State = middleware.StateNoPort
			default:
				one.address = net.JoinHostPort(pod.Status.PodIP, strconv.Itoa(int(port)))
			}
			out = append(out, one)
		}
	}
	return out
}

func declared(ports []cluster.ContainerPort) (out []middleware.Port) {
	for _, p := range ports {
		out = append(out, middleware.Port{Name: p.Name, Number: p.ContainerPort})
	}
	return out
}

func groupOf(pod cluster.Pod) string {
	for _, label := range clusterLabels {
		if name := pod.Labels[label]; name != "" {
			return name
		}
	}
	if pod.Labels["app.kubernetes.io/name"] == "tidb-cluster" && pod.Labels["app.kubernetes.io/instance"] != "" { // TiDB Operator 第一代
		return pod.Labels["app.kubernetes.io/instance"]
	}
	if hash := pod.Labels["pod-template-hash"]; hash != "" { // 归 Deployment 管的，隔着一层 ReplicaSet
		return strings.TrimSuffix(pod.Summary.OwnerName, "-"+hash)
	}
	return cmp.Or(pod.Summary.OwnerName, pod.Summary.Name)
}

// grouped 合成一套套：名字一样的，与它们自己说跟着谁、看着谁的。对不上的各算各的
func grouped(all []*found) [][]*found {
	parent := map[*found]*found{}
	var root func(*found) *found
	root = func(one *found) *found {
		if p := parent[one]; p != nil {
			return root(p)
		}
		return one
	}
	join := func(a, b *found) {
		if a, b = root(a), root(b); a != b {
			parent[a] = b
		}
	}
	for i, one := range all {
		for _, other := range all[:i] {
			if one.kind == other.kind && one.pod.Namespace == other.pod.Namespace && one.group == other.group {
				join(one, other)
			}
		}
		if one.answer == nil {
			continue
		}
		for _, address := range one.answer.Follows {
			if primary := at(all, one, address); primary != nil {
				join(one, primary)
			}
		}
	}
	var order []*found
	members := map[*found][]*found{}
	for _, one := range all {
		r := root(one)
		if members[r] == nil {
			order = append(order, r)
		}
		members[r] = append(members[r], one)
	}
	out := make([][]*found, 0, len(order))
	for _, r := range order {
		out = append(out, members[r])
	}
	return out
}

// at 谁在 address 上：主机可能是 Pod 的地址，也可能是它在 K8s 里的名字（cache-0.cache-headless.shop.svc），不写命名空间的是同一个里的
func at(all []*found, from *found, address string) *found {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil
	}
	parts := append(strings.Split(host, "."), "", "")
	namespace := cmp.Or(parts[2], from.pod.Namespace)
	for _, one := range all {
		if one.Role != middleware.RoleRedis {
			continue
		}
		if slices.Contains(one.podIPs, host) || net.ParseIP(host) == nil && one.Pod == parts[0] && one.pod.Namespace == namespace {
			return one
		}
	}
	return nil
}
