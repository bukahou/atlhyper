package services

import (
	"cmp"
	"slices"

	"AtlHyper/atlhyper_master/services/servicenaming"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/machine"
)

// boxAt 一个框：一个应用在一组环境里
type boxAt struct {
	app      string
	outside  bool
	envGroup string
}

func (b boxAt) id() string {
	if b.outside {
		return machine.OutsideNamespaceOf(b.app) + "@" + b.envGroup
	}
	return b.app + "@" + b.envGroup
}

// 框里的一块从左到右排在哪一段：调进来的、网关、业务（按调用深度再分几列）、它们用的
const (
	slotCallers = 0
	slotEdge    = 1
	slotApp     = 1 // 加上 Depth（从 1 起）
	slotUsed    = 100
)

// boxServices 依赖图按应用与环境分框：要紧的框在前，其余忙的在前。入口、数据库画进用到它的每一个框；
// 两个框之间的调用在两边各画一块对方的服务（Guest），线不穿过别的框
func boxServices(m *model.ServiceMapView, snap *cluster.ClusterSnapshot, colors map[servicenaming.ColorKey]int) {
	home := identifyNodes(m, snap, colors)
	nodes := make(map[string]*model.ServiceMapNode, len(m.Nodes))
	for i := range m.Nodes {
		nodes[m.Nodes[i].ID] = &m.Nodes[i]
	}
	b := boxBuilder{nodes: nodes, home: home, boxes: map[boxAt]*boxDraft{}, entryRPS: entryRates(m, snap)}
	for _, n := range m.Nodes {
		if n.Kind == "service" {
			b.tile(home[n.ID], n.ID, slotOf(n), false)
		}
	}
	for i, e := range m.Edges {
		b.link(i, e)
	}
	m.Boxes = b.done()
	m.Focus = focusOf(m)
}

// identifyNodes 每个服务方块的身份，返回它在哪个框里
func identifyNodes(m *model.ServiceMapView, snap *cluster.ClusterSnapshot, colors map[servicenaming.ColorKey]int) map[string]boxAt {
	refOf := func(n *model.ServiceMapNode) apm.ServiceRef {
		return apm.ServiceRef{Namespace: n.Namespace, Name: n.Name, Environment: n.Environment}
	}
	var refs []apm.ServiceRef
	for i := range m.Nodes {
		if m.Nodes[i].Kind == "service" {
			refs = append(refs, refOf(&m.Nodes[i]))
		}
	}
	ids := identitiesOf(snap, refs, colors)
	home := map[string]boxAt{}
	for i := range m.Nodes {
		n := &m.Nodes[i]
		if n.Kind != "service" {
			continue
		}
		id := ids[refOf(n)]
		n.Identity = &id
		home[n.ID] = boxOf(id)
	}
	return home
}

// identitiesOf 这几个服务的身份；快照里没有自己的记录的（只被别人调过）也要有
func identitiesOf(snap *cluster.ClusterSnapshot, refs []apm.ServiceRef, colors map[servicenaming.ColorKey]int) map[apm.ServiceRef]model.ServiceIdentityView {
	seen := servicenaming.SeenIn(snap)
	at := map[apm.ServiceRef]int{}
	for i, s := range seen {
		at[apm.ServiceRef{Namespace: s.Namespace, Name: s.Name, Environment: s.Environment}] = i
	}
	for _, ref := range refs {
		if _, ok := at[ref]; !ok {
			at[ref] = len(seen)
			seen = append(seen, servicenaming.Seen{Namespace: ref.Namespace, Name: ref.Name, Environment: ref.Environment, Traced: true})
		}
	}
	ids := servicenaming.Identities(seen, colors)
	out := make(map[apm.ServiceRef]model.ServiceIdentityView, len(refs))
	for _, ref := range refs {
		out[ref] = ids[at[ref]]
	}
	return out
}

func boxOf(id model.ServiceIdentityView) boxAt {
	return boxAt{app: id.App, outside: id.Outside, envGroup: id.EnvGroup}
}

func slotOf(n model.ServiceMapNode) int {
	if n.Tier == model.MapTierEdge {
		return slotEdge
	}
	return slotApp + n.Depth
}

// entryRates 每个入口域名每秒多少请求（最近几分钟）；它的后端也收别的域名的请求时说不出来，不给
func entryRates(m *model.ServiceMapView, snap *cluster.ClusterSnapshot) map[string]float64 {
	hosts := map[string]int{} // 后端 → 有几个域名转给它
	routes := snap.EntryRoutes()
	for _, r := range routes {
		for _, backend := range r.Backends {
			hosts[backend]++
		}
	}
	rate := map[string]float64{}
	for _, s := range snap.OTel.SLOIngress {
		rate[s.ServiceKey] = s.RPS
	}
	out := map[string]float64{}
	for _, r := range routes {
		sum, known := 0.0, len(r.Backends) > 0
		for _, backend := range r.Backends {
			v, ok := rate[backend]
			known = known && ok && hosts[backend] == 1
			sum += v
		}
		if known {
			out["entry:"+r.Host] = sum
		}
	}
	return out
}

type boxDraft struct {
	box   model.ServiceMapBox
	slots map[string]int // 每一块在哪一段
}

type boxBuilder struct {
	nodes    map[string]*model.ServiceMapNode
	home     map[string]boxAt
	boxes    map[boxAt]*boxDraft
	entryRPS map[string]float64
}

func (b *boxBuilder) draft(at boxAt) *boxDraft {
	d := b.boxes[at]
	if d == nil {
		d = &boxDraft{box: model.ServiceMapBox{ID: at.id(), Title: at.app, Outside: at.outside, EnvGroup: at.envGroup, Environments: []string{}, Tone: model.ToneOK,
			Tiles: []model.ServiceMapTile{}, Links: []model.ServiceMapBoxed{}}, slots: map[string]int{}}
		b.boxes[at] = d
	}
	return d
}

// tile 框里加一块，返回它的键；别的框的服务调进来与被调各是一块
func (b *boxBuilder) tile(at boxAt, nodeID string, slot int, guest bool) string {
	d, key := b.draft(at), nodeID
	if guest && slot == slotCallers {
		key = "from:" + nodeID
	}
	if _, ok := d.slots[key]; !ok {
		d.slots[key] = slot
		t := model.ServiceMapTile{Key: key, NodeID: nodeID, Guest: guest}
		if n := b.nodes[nodeID]; n.Kind == "service" {
			t.RPS = &n.RPS
		} else if v, ok := b.entryRPS[nodeID]; ok {
			t.RPS = &v
		}
		d.box.Tiles = append(d.box.Tiles, t)
	}
	return key
}

func (b *boxBuilder) link(i int, e model.ServiceMapEdge) {
	src, dst := b.nodes[e.Source], b.nodes[e.Target]
	if src == nil || dst == nil {
		return
	}
	rps := &e.RPS
	if src.Kind == "entry" {
		rps = nil
		if v, ok := b.entryRPS[e.Source]; ok {
			rps = &v
		}
	}
	join := func(at boxAt, source, target string) {
		d := b.draft(at)
		d.box.Links = append(d.box.Links, model.ServiceMapBoxed{Source: source, Target: target, Edge: i, RPS: rps})
	}
	from, fromOK := b.home[e.Source]
	to, toOK := b.home[e.Target]
	switch {
	case !fromOK && toOK: // 入口
		join(to, b.tile(to, e.Source, slotCallers, false), e.Target)
	case fromOK && !toOK: // 数据库
		key := b.tile(from, e.Target, slotUsed, false)
		b.addRPS(from, key, e.RPS)
		join(from, e.Source, key)
	case from == to:
		join(from, e.Source, e.Target)
	case fromOK && toOK:
		join(from, e.Source, b.tile(from, e.Target, slotUsed, true))
		join(to, b.tile(to, e.Source, slotCallers, true), e.Target)
	}
}

// addRPS 数据库在一个框里的请求数：只加这个框里的服务对它的调用
func (b *boxBuilder) addRPS(at boxAt, key string, rps float64) {
	tiles := b.boxes[at].box.Tiles
	i := slices.IndexFunc(tiles, func(t model.ServiceMapTile) bool { return t.Key == key })
	if tiles[i].RPS != nil {
		rps += *tiles[i].RPS
	}
	tiles[i].RPS = &rps
}

func TroubleRank(t model.Tone) int {
	switch t {
	case model.ToneCrit:
		return 0
	case model.ToneWarn:
		return 1
	}
	return 2
}

func rpsOf(t model.ServiceMapTile) float64 {
	if t.RPS == nil {
		return 0
	}
	return *t.RPS
}

func (b *boxBuilder) done() []model.ServiceMapBox {
	out := make([]model.ServiceMapBox, 0, len(b.boxes))
	for _, d := range b.boxes {
		b.finish(d)
		out = append(out, d.box)
	}
	slices.SortFunc(out, func(x, y model.ServiceMapBox) int {
		return cmp.Or(cmp.Compare(TroubleRank(x.Tone), TroubleRank(y.Tone)), cmp.Compare(y.RPS, x.RPS), cmp.Compare(x.ID, y.ID))
	})
	return out
}

// finish 排好一个框里的块：用不到的段不占列，同一列里要紧的、忙的在前；汇总框的颜色、忙不忙、环境名、标题
func (b *boxBuilder) finish(d *boxDraft) {
	slots := []int{}
	for _, s := range d.slots {
		if !slices.Contains(slots, s) {
			slots = append(slots, s)
		}
	}
	slices.Sort(slots)
	d.box.Columns = len(slots)
	namespaces := map[string]bool{}
	for i := range d.box.Tiles {
		t := &d.box.Tiles[i]
		t.Column = slices.Index(slots, d.slots[t.Key])
		n := b.nodes[t.NodeID]
		if t.Guest {
			continue
		}
		if TroubleRank(n.Status.Tone) < TroubleRank(d.box.Tone) {
			d.box.Tone = n.Status.Tone
		}
		if n.Kind == "service" {
			d.box.RPS = max(d.box.RPS, n.RPS)
			namespaces[n.Namespace] = true
			if !slices.Contains(d.box.Environments, n.Environment) {
				d.box.Environments = append(d.box.Environments, n.Environment)
			}
		}
	}
	slices.Sort(d.box.Environments)
	if d.box.Title == "" && !d.box.Outside && len(namespaces) == 1 {
		for ns := range namespaces {
			d.box.Title = ns
		}
	}
	slices.SortStableFunc(d.box.Tiles, func(x, y model.ServiceMapTile) int {
		nx, ny := b.nodes[x.NodeID], b.nodes[y.NodeID]
		return cmp.Or(cmp.Compare(x.Column, y.Column), cmp.Compare(TroubleRank(nx.Status.Tone), TroubleRank(ny.Status.Tone)), cmp.Compare(rpsOf(y), rpsOf(x)), cmp.Compare(nx.Name, ny.Name), cmp.Compare(x.Key, y.Key))
	})
}
