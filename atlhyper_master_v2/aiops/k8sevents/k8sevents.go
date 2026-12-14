// Package k8sevents 开事件时把成员的 K8s 事件记下来：K8s 只保留约 1 小时，过期后快照里就没有了。
//
// 引擎在一起事件警告 / 事件中期间，每轮（只认这一轮真采到的 K8s 事件）从快照取成员对象（Pod、节点、工作负载及其 ReplicaSet）
// 的全部 K8s 事件，按（对象、原因、文字）去重。首次 / 最近 / 次数取 K8s 事件自己记的：同一条在连续几轮快照里都在时
// 次数不累加；同一个键有几条 K8s 事件（各自计数）时按各条最近一次见到的次数相加，过期了的那条也照算。
// 每起最多 aiops.IncidentK8sEventsMax 行（先到先记，到上限后只更新已有的行），文字截到 aiops.IncidentK8sEventMessageMax 字节。
// 来源命中测试工具名单前缀的不记（与 K8s 事件落库同一个判断 testtools.List.HasEventSource）
package k8sevents

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"sync"
	"unicode/utf8"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/testtools"
)

// Object 一个成员对象（K8s 的类型、命名空间、名字；集群级对象命名空间为空）
type Object struct {
	Kind      string
	Namespace string
	Name      string
}

// Group 一起事件这一轮的成员对象
type Group struct {
	IncidentID string
	Objects    []Object
}

// entityKinds 实体 / 主体类型 → K8s 类型（logs、ingress、runtime 等不是 K8s 对象、或名字不是 K8s 名字的不取）
var entityKinds = map[string]string{
	"pod": "Pod", "node": "Node", "service": "Service",
	"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet", "job": "Job", "cronjob": "CronJob",
}

// ObjectsOf 一起事件的成员对象：主体（工作负载）与它的成员实体；主体是 Deployment 时再加上它的 ReplicaSet（按快照里的上级）
func ObjectsOf(snap *cluster.ClusterSnapshot, subjectKey string, members []string) []Object {
	seen := map[Object]bool{}
	var out []Object
	add := func(o Object) {
		if !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	for _, key := range append([]string{subjectKey}, members...) {
		ns, typ, name := aiops.SplitEntityKey(key)
		kind, ok := entityKinds[typ]
		if !ok || name == "" {
			continue
		}
		if kind == "Node" {
			ns = ""
		}
		add(Object{Kind: kind, Namespace: ns, Name: name})
		if kind == "Deployment" && snap != nil {
			for i := range snap.ReplicaSets {
				rs := &snap.ReplicaSets[i].CommonMeta
				if rs.Namespace == ns && rs.OwnerKind == "Deployment" && rs.OwnerName == name {
					add(Object{Kind: "ReplicaSet", Namespace: ns, Name: rs.Name})
				}
			}
		}
	}
	return out
}

// objectOf 一条 K8s 事件说的是哪个对象（节点的事件不看命名空间）
func objectOf(e *cluster.Event) Object {
	o := Object{Kind: e.InvolvedObject.Kind, Namespace: e.InvolvedObject.Namespace, Name: e.InvolvedObject.Name}
	if o.Kind == "Node" {
		o.Namespace = ""
	}
	return o
}

// rowKey 去重键：对象、原因、文字（全文的哈希）
type rowKey struct {
	object Object
	reason string
	hash   string
}

// row 一行在内存里的样子：各条 K8s 事件（按 UID）最近一次见到的次数，与最近一次写进库的值
type row struct {
	counts  map[string]int64
	written database.AIOpsIncidentK8sEvent
}

type incidentState struct {
	objects map[Object]bool // 进行期间见过的成员对象（并集：换了名字的旧 Pod 过后补上来的事件也记）
	rows    map[rowKey]*row
}

// Tracker 各集群在进行的事件已记下的行：只写有变化的，事件不在进行了就去掉（之后不再记）
type Tracker struct {
	mu       sync.Mutex
	clusters map[string]map[string]*incidentState
}

// NewTracker 创建
func NewTracker() *Tracker {
	return &Tracker{clusters: map[string]map[string]*incidentState{}}
}

// Observe 一轮（调用方须先确认这一轮的 K8s 事件是真采到的）：groups 是这一轮还在警告 / 事件中的事件与成员对象，
// events 是快照里的 K8s 事件。返回要写进库的行（新的、或首次 / 最近 / 次数 / 类型变了的）
func (t *Tracker) Observe(clusterID string, groups []Group, events []cluster.Event, tools testtools.List) []*database.AIOpsIncidentK8sEvent {
	t.mu.Lock()
	defer t.mu.Unlock()
	previous := t.clusters[clusterID]
	current := make(map[string]*incidentState, len(groups))
	owners := map[Object][]string{}
	for _, g := range groups {
		st := previous[g.IncidentID]
		if st == nil {
			st = &incidentState{objects: map[Object]bool{}, rows: map[rowKey]*row{}}
		}
		current[g.IncidentID] = st
		for _, o := range g.Objects {
			st.objects[o] = true
		}
	}
	t.clusters[clusterID] = current
	for id, st := range current {
		for o := range st.objects {
			owners[o] = append(owners[o], id)
		}
	}
	if len(owners) == 0 {
		return nil
	}

	// 先到先记：按首次先后处理，到上限时留下的是最早的
	picked := make([]*cluster.Event, 0)
	for i := range events {
		e := &events[i]
		if tools.HasEventSource(e.InvolvedObject.APIVersion) || len(owners[objectOf(e)]) == 0 {
			continue
		}
		picked = append(picked, e)
	}
	sort.SliceStable(picked, func(i, j int) bool {
		if !picked[i].FirstTimestamp.Equal(picked[j].FirstTimestamp) {
			return picked[i].FirstTimestamp.Before(picked[j].FirstTimestamp)
		}
		return picked[i].Name < picked[j].Name
	})

	changed := map[*row]bool{}
	var order []*row
	for _, e := range picked {
		o := objectOf(e)
		full := e.Message
		key := rowKey{object: o, reason: e.Reason, hash: hashOf(full)}
		uid := e.UID
		if uid == "" {
			uid = e.Namespace + "/" + e.Name
		}
		for _, id := range owners[o] {
			st := current[id]
			r := st.rows[key]
			if r == nil {
				if len(st.rows) >= aiops.IncidentK8sEventsMax {
					continue
				}
				r = &row{counts: map[string]int64{}, written: database.AIOpsIncidentK8sEvent{
					IncidentID: id, InvolvedKind: o.Kind, Namespace: o.Namespace, Name: o.Name, Reason: e.Reason,
					Message: cut(full, aiops.IncidentK8sEventMessageMax), MessageHash: key.hash,
				}}
				st.rows[key] = r
				changed[r] = true
				order = append(order, r)
			}
			next := r.written
			r.counts[uid] = max(r.counts[uid], int64(e.Count))
			next.Count = 0
			for _, n := range r.counts {
				next.Count += n
			}
			if next.FirstAt.IsZero() || e.FirstTimestamp.Before(next.FirstAt) {
				next.FirstAt = e.FirstTimestamp
			}
			if e.LastTimestamp.After(next.LastAt) {
				next.LastAt = e.LastTimestamp
				next.Type = e.Type
			}
			if next.Type == "" {
				next.Type = e.Type
			}
			if next != r.written {
				if !changed[r] {
					changed[r] = true
					order = append(order, r)
				}
				r.written = next
			}
		}
	}
	out := make([]*database.AIOpsIncidentK8sEvent, 0, len(order))
	for _, r := range order {
		saved := r.written
		out = append(out, &saved)
	}
	return out
}

// hashOf 文字全文的哈希（去重键的一部分：截断后相同、全文不同的两条分开记）
func hashOf(message string) string {
	sum := sha256.Sum256([]byte(message))
	return hex.EncodeToString(sum[:16])
}

// cut 截到最多 limit 字节，不切断一个字
func cut(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	end := limit
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}
