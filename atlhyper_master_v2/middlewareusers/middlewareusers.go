// Package middlewareusers 谁在用哪一套数据库、缓存：链路里调用方写的地址，按快照里真有的 Service、Pod、节点对到认出来的那一套。
// 只按地址对，⛔ 不按名字猜；对不上的按地址各算一处，写明为什么
package middlewareusers

import (
	"cmp"
	"slices"
	"strings"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/middleware"
)

// 对不上认出来的任何一套，是为什么
const (
	WhyOutside       = "outside"        // 地址在这个集群里找不到：多半在集群外面
	WhyNotRecognized = "not_recognized" // 是集群里的 Service 或 Pod，但后面跑的不是认得出的那几种
	WhyAmbiguous     = "ambiguous"      // 一个地址对上了不止一套
	WhyOwnMachine    = "own_machine"    // 应用写的是它自己那台机器（localhost、套接字文件）
	WhyNoAddress     = "no_address"     // 应用没有写连的是哪个地址
)

// Place 只从链路里看到的一处
type Place struct {
	ID      string
	Kind    string // 应用写的种类，小写
	Address string // 主机[:端口]；没有写、是它自己那台机器的为空
	Why     string // Why*
	// Candidates 对上了不止一套时是哪几套（System.ID）
	Candidates []string
}

// User 一个服务用着一处
type User struct {
	apm.ServiceRef
	Databases []string // 用到的库名
	Addresses []string // 它写的地址，去重
	Count     int64
	Errors    int64
	PerSecond float64
	AvgMs     float64
	P95Ms     float64 // 连着同一套的几个地址时取大的
}

// Users 一个集群里谁在用哪一处
type Users struct {
	places []Place
	users  map[string][]User // 一套的 System.ID，或 Place.ID
	nodes  map[[2]string][]string
}

// Of 按快照里最近一次报的认。Station 没有报（旧的版本、没有查成）时是空的，Known 为假
func Of(snap *cluster.ClusterSnapshot) *Users {
	u := &Users{users: map[string][]User{}, nodes: map[[2]string][]string{}}
	if !Known(snap) {
		return u
	}
	where := locatorOf(snap)
	seen := map[string]bool{}
	for i := range snap.Middleware.Calls {
		c := &snap.Middleware.Calls[i]
		address := addressOf(c.Host, c.Port)
		if address == "" && apm.EmbeddedDatabase(c.System) {
			continue // 跑在应用自己进程里的，不是另一处
		}
		id, place := where.locate(c)
		if place != nil && !seen[id] {
			seen[id] = true
			u.places = append(u.places, *place)
		}
		u.add(id, c, address)
	}
	for _, list := range u.users {
		slices.SortFunc(list, func(a, b User) int {
			return cmp.Or(cmp.Compare(b.PerSecond, a.PerSecond), cmp.Compare(b.Count, a.Count), strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Name, b.Name), strings.Compare(a.Environment, b.Environment))
		})
	}
	slices.SortFunc(u.places, func(a, b Place) int { return strings.Compare(a.ID, b.ID) })
	return u
}

// Known Station 这一次查到了谁连着哪几处
func Known(snap *cluster.ClusterSnapshot) bool {
	return snap != nil && snap.Middleware != nil && snap.Middleware.CallsAt != nil
}

// add 同一个服务连同一处的几行合成一个；分位数没法合并，取大的
func (u *Users) add(id string, c *middleware.Call, address string) {
	ref := apm.ServiceRef{Namespace: c.Namespace, Name: c.Service, Environment: c.Environment}
	at := slices.IndexFunc(u.users[id], func(one User) bool { return one.ServiceRef == ref })
	if at < 0 {
		at, u.users[id] = len(u.users[id]), append(u.users[id], User{ServiceRef: ref})
	}
	one := &u.users[id][at]
	if total := one.Count + c.Count; total > 0 {
		one.AvgMs = (one.AvgMs*float64(one.Count) + c.AvgMs*float64(c.Count)) / float64(total)
	}
	one.Count, one.Errors, one.PerSecond, one.P95Ms = one.Count+c.Count, one.Errors+c.Errors, one.PerSecond+c.PerSecond, max(one.P95Ms, c.P95Ms)
	one.Databases = merged(one.Databases, c.Databases...)
	if address != "" {
		one.Addresses = merged(one.Addresses, address)
	}
	databases := c.Databases
	if len(databases) == 0 {
		databases = []string{""}
	}
	for _, name := range databases {
		node := apm.DatabaseNodeID(c.System, name)
		for _, caller := range []string{"", apm.ServiceNodeID(c.Namespace, c.Service, c.Environment)} {
			key := [2]string{caller, node}
			u.nodes[key] = merged(u.nodes[key], id)
		}
	}
}

func merged(list []string, more ...string) []string {
	out := append(slices.Clone(list), more...)
	slices.Sort(out)
	return slices.Compact(out)
}

// Of 一处有哪几个服务在用，用得多的在前。id 是一套的 System.ID，或 Place.ID
func (u *Users) Of(id string) []User { return u.users[id] }

// Places 对不上认出来的任何一套的各处，按编号排
func (u *Users) Places() []Place { return u.places }

// Behind 拓扑里的一个数据库节点（apm.DatabaseNodeID）是哪几处：几套里有同名的库时不止一处。
// caller 是调用方的节点编号，给了时只看它连的；空串是全部服务
func (u *Users) Behind(caller, databaseNode string) []string {
	return u.nodes[[2]string{caller, databaseNode}]
}
