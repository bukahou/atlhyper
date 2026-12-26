package blame

import (
	"cmp"
	"net"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/apm"
)

// Place 一处数据库、外部地址；几样都相同才是同一处。库名相同、地址不同的是两处（预发与正式各一套，各用各的 Redis）
type Place struct {
	// Kind aiops.SharedDatabase / SharedExternal；Name 数据库是「种类:库名」，没有库名的只有种类；外部地址是主机名
	Kind, Name string
	Unnamed    bool // 数据库没有库名
	// Address 数据库在哪个地址（归一过，见 normalAddress；调着几个的用逗号隔开）；没报、说不准为空串
	Address string
	// Within 光看地址认不准时，只在这个范围里算同一处：同一个命名空间与环境，或只有这个服务自己；认得准为空串
	Within string
}

// PlaceOf 这一组调用调的是哪一处；进程里的库不是别处，ok 为 false
func PlaceOf(m *apm.CallMinutes) (p Place, ok bool) {
	if m.DBSystem == "" {
		return Place{Kind: aiops.SharedExternal, Name: m.PeerHost}, true
	}
	p = Place{Kind: aiops.SharedDatabase, Name: apm.DatabaseNodeName(m.DBSystem, m.DBName), Unnamed: m.DBName == ""}
	self := aiops.ServiceKey(m.Namespace, m.Service, m.Environment)
	around := strings.Join([]string{m.K8sNamespace, m.Environment}, "@")
	if m.K8sNamespace == "" {
		around = strings.Join([]string{m.Namespace, m.Environment}, "@")
	}
	var known []string
	private, vague := false, false
	for _, raw := range m.Addresses {
		switch addr, reach := normalAddress(raw, m.K8sNamespace); reach {
		case reachEverywhere:
			known = append(known, addr)
		case reachAround:
			known, vague = append(known, addr), true
		case reachSelf:
			private = true
		}
	}
	slices.Sort(known)
	known = slices.Compact(known)
	switch {
	case len(m.Addresses) > apm.MaxCallAddresses: // 没取全，说不准是哪一个
		p.Within = around
	case len(known) > 0:
		p.Address = strings.Join(known, ",")
		if vague {
			p.Within = around
		}
	case private:
		p.Within = self
	case embedded[m.DBSystem]:
		return Place{}, false
	default:
		p.Within = around
	}
	return p, true
}

// embedded 跑在应用进程里的数据库（OpenTelemetry 的 db.system 取值，新旧两种写法）：没报地址时就是它自己进程里的那一个。
// 它慢就是这个服务自己慢；库名还常是每次启动随机起的
var embedded = map[string]bool{"h2": true, "h2database": true, "hsqldb": true, "derby": true, "sqlite": true}

// 一个地址在多大范围里说的是同一处
type reach int

const (
	reachNone       reach = iota // 不是地址
	reachSelf                    // 本机地址、套接字文件：各服务是各自的
	reachAround                  // 只有短名、又不知道在哪个命名空间
	reachEverywhere              // 整个集群里都是同一处
)

// normalAddress 同一个地址的几种写法归一：小写、不带端口，K8s 的域名只留「名字.命名空间」（Pod 的多一段），短名补上调用方的命名空间
func normalAddress(raw, namespace string) (string, reach) {
	host := strings.TrimSpace(raw)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if strings.Contains(host, "/") {
		return "", reachSelf
	}
	if host == "" || strings.ContainsAny(host, "|, \t") {
		return "", reachNone
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsUnspecified() {
			return "", reachSelf
		}
		return ip.String(), reachEverywhere
	}
	labels := strings.Split(host, ".")
	switch {
	case labels[len(labels)-1] == "localhost":
		return "", reachSelf
	case len(labels) == 1 && namespace == "":
		return host, reachAround
	case len(labels) == 1:
		return host + "." + namespace, reachEverywhere
	}
	for _, at := range []int{2, 3} {
		if len(labels) > at && labels[at] == "svc" {
			return strings.Join(labels[:at], "."), reachEverywhere
		}
	}
	return host, reachEverywhere
}

// key 认同一处用的一段字（与种类、名字合起来）；只比相等，不拆
func (p Place) key() string { return p.Address + "|" + p.Within }

// ComparePlaces 固定的先后
func ComparePlaces(a, b Place) int {
	return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name), cmp.Compare(a.key(), b.key()))
}

// addressToSay 写给人看时要带上的地址：没有库名、同名的不止一处（all 是眼下看得到的各处）时才写，别的时候名字已经够了
func (p Place) addressToSay(all []Place) string {
	if p.Kind != aiops.SharedDatabase {
		return ""
	}
	if !p.Unnamed && !slices.ContainsFunc(all, func(o Place) bool { return o.Kind == p.Kind && o.Name == p.Name && o != p }) {
		return ""
	}
	if list := strings.Split(p.Address, ","); len(list) > saidAddresses {
		return strings.Join(list[:saidAddresses], ",") + ",…"
	}
	return p.Address
}

// saidAddresses 写给人看时最多写几个地址
const saidAddresses = 2

// Databases 拓扑里各服务调的每一个数据库各是哪一处（拓扑把库名相同的画成一个节点）
type Databases struct {
	called map[[2]string][]Place // 服务的节点编号、数据库的节点编号 → 哪几处
	all    []Place
}

// DatabasesOf 按每分钟的数里带的地址认
func DatabasesOf(topo *apm.Topology) *Databases {
	d := &Databases{called: map[[2]string][]Place{}}
	for i := range topo.CallMinutes {
		m := &topo.CallMinutes[i]
		if m.DBSystem == "" {
			continue
		}
		key := [2]string{apm.ServiceNodeID(m.Namespace, m.Service, m.Environment), apm.DatabaseNodeID(m.DBSystem, m.DBName)}
		if _, ok := d.called[key]; !ok {
			d.called[key] = nil // 进程里的库也记着：知道它不是别处
		}
		if p, ok := PlaceOf(m); ok && !slices.Contains(d.called[key], p) {
			d.called[key], d.all = append(d.called[key], p), append(d.all, p)
		}
	}
	return d
}

// CalledBy 这个服务调的这个数据库是哪几处；没有每分钟的数的（旧版 Station），按没报地址的认
func (d *Databases) CalledBy(serviceID, databaseID string) []Place {
	if places, ok := d.called[[2]string{serviceID, databaseID}]; ok {
		return places
	}
	m := apm.CallMinutes{}
	m.DBSystem, m.DBName, _ = strings.Cut(databaseID, ":")
	m.Namespace, m.Service, m.Environment, _ = apm.ParseServiceNodeID(serviceID)
	if p, ok := PlaceOf(&m); ok {
		return []Place{p}
	}
	return nil
}

// AddressToSay 写给人看时要带上的地址（addressToSay）
func (d *Databases) AddressToSay(p Place) string { return p.addressToSay(d.all) }
