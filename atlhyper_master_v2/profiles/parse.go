package profiles

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/google/pprof/profile"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// Classifier 一帧算自己的代码还是库、哪些函数是等待函数（与错误合并的堆栈同一份规则，由装配方注入）
type Classifier struct {
	ClassOf func(function, file string) string // model.ProfileClassOwn / ProfileClassLib
	IsWait  func(function string) bool
}

// 树的裁剪：先按 0.5% 合并小节点；存下来的 gzip JSON 超过上限时按更高的占比重裁
var pruneSteps = []float64{0.005, 0.01, 0.02, 0.05, 0.1}

// maxTreeBytes 一次剖析存下来的树的上限（gzip 后）
const maxTreeBytes = 2 << 20

// topSize 「占得最多的」列几行
const topSize = 10

// dbBlockedShare 协程里停在数据库调用上的占到这个比例，结论就说「多数停在数据库」
const dbBlockedShare = 0.3

// 每种剖析取哪个值（pprof 的 sample type）与总量的单位
var valueTypes = map[string]struct{ sampleType, unit string }{
	command.ProfileCPU:       {"cpu", "nanoseconds"},
	command.ProfileHeap:      {"inuse_space", "bytes"},
	command.ProfileGoroutine: {"goroutine", "goroutines"},
}

// 常见的等待（按协程的入口函数认，函数名是结构化的标识）：给代码，前端出说法
var waitLabels = []struct{ prefix, code string }{
	{"net/http.(*persistConn).", "profile.idle_conns"},
	{"go.opentelemetry.io/", "profile.telemetry"},
	{"runtime.", "profile.runtime_bg"},
}

// 结论的代码
const (
	NoteBlockedOnDB = "profile.blocked_on_db" // {count, pct}
	NoteBlockedMost = "profile.blocked_most"  // {function, count, pct}
	NoteTopOwn      = "profile.top_own"       // {function, pct}
	NoteTopLib      = "profile.top_lib"       // {function, pct}
)

// dbPackagePrefix 停在这个包里的协程算「停在数据库调用上」
const dbPackagePrefix = "database/sql."

type frame struct{ fn, file string }

type node struct {
	name, file string
	value      int64
	blocked    bool
	children   map[string]*node
}

func (n *node) child(f frame) *node {
	if n.children == nil {
		n.children = map[string]*node{}
	}
	c, ok := n.children[f.fn]
	if !ok {
		c = &node{name: f.fn, file: f.file}
		n.children[f.fn] = c
	}
	return c
}

// Parsed 解析出的结果（树已裁剪、gzip）
type Parsed struct {
	Total  model.ProfileTotal
	TreeGz []byte
	Top    []model.ProfileTopItem
	Note   *model.ProfileNote
}

// Parse 解析 Agent 交回的剖析文件（gzip 的 protobuf）：合成调用树、算「占得最多的」与一句结论
func Parse(raw []byte, kind string, cls Classifier) (*Parsed, error) {
	vt, ok := valueTypes[kind]
	if !ok {
		return nil, fmt.Errorf("%w：种类 %q", model.ErrProfileInvalid, kind)
	}
	inflated, err := inflateProfile(raw)
	if err != nil {
		return nil, err
	}
	p, err := profile.ParseData(inflated)
	if err != nil {
		return nil, fmt.Errorf("解析剖析文件: %w", err)
	}
	idx := len(p.SampleType) - 1
	for i, st := range p.SampleType {
		if st.Type == vt.sampleType {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("剖析文件里没有值")
	}

	root := &node{}
	flat := map[string]int64{}
	flatFile := map[string]string{}
	var total, dbBlocked int64
	for _, s := range p.Sample {
		if idx >= len(s.Value) || s.Value[idx] <= 0 {
			continue
		}
		v := s.Value[idx]
		frames := stackOf(s)
		if len(frames) == 0 {
			continue
		}
		total += v
		at := -1      // 协程停住的地方（frames 里的下标）
		mark := false // 停在自己的代码上才在树上标「停住」；全是库的协程（空闲连接、回收协程）不标
		if kind == command.ProfileGoroutine {
			at, mark = blockedAt(frames, cls)
			if hasPrefixFrame(frames, dbPackagePrefix) {
				dbBlocked += v
			}
		}
		cur := root
		for i, f := range frames {
			cur = cur.child(f)
			cur.value += v
			if i == at && mark {
				cur.blocked = true
			}
		}
		key := frames[len(frames)-1]
		if at >= 0 {
			key = frames[at]
		}
		flat[key.fn] += v
		flatFile[key.fn] = key.file
	}
	root.value = total

	out := &Parsed{Total: model.ProfileTotal{Value: total, Unit: vt.unit}, Top: topOf(flat, flatFile, kind, cls)}
	out.Note = noteOf(out.Top, total, dbBlocked, kind)
	for _, pct := range pruneSteps {
		tree := prune(root, "all", total, pct, cls)
		gz, err := gzipJSON(tree)
		if err != nil {
			return nil, err
		}
		if len(gz) <= maxTreeBytes || pct == pruneSteps[len(pruneSteps)-1] {
			out.TreeGz = gz
			break
		}
	}
	return out, nil
}

// stackOf 一个样本的调用栈，从根到叶；内联的函数按调用顺序展开
func stackOf(s *profile.Sample) []frame {
	var out []frame
	for i := len(s.Location) - 1; i >= 0; i-- {
		lines := s.Location[i].Line
		for j := len(lines) - 1; j >= 0; j-- {
			if f := lines[j].Function; f != nil && f.Name != "" {
				out = append(out, frame{fn: f.Name, file: f.Filename})
			}
		}
	}
	return out
}

// blockedAt 协程停在等待函数上时，「停住的地方」= 离它最近的自己的代码（own 为真）；
// 全是库时取协程的入口函数（最靠根的一帧）给「占得最多的」，但它不是停住的地方（own 为假，树上不标，
// 否则共用的入口节点会整段变成「停住」）。没停在等待函数上（正在跑）返回 -1
func blockedAt(frames []frame, cls Classifier) (at int, own bool) {
	if cls.IsWait == nil || !cls.IsWait(frames[len(frames)-1].fn) {
		return -1, false
	}
	for i := len(frames) - 1; i >= 0; i-- {
		if classOf(frames[i], cls) == model.ProfileClassOwn {
			return i, true
		}
	}
	return 0, false
}

func hasPrefixFrame(frames []frame, prefix string) bool {
	for _, f := range frames {
		if strings.HasPrefix(f.fn, prefix) {
			return true
		}
	}
	return false
}

func classOf(f frame, cls Classifier) string {
	if cls.ClassOf == nil {
		return model.ProfileClassLib
	}
	return cls.ClassOf(f.fn, f.file)
}

// topOf 「占得最多的」：按值从大到小取前 topSize 个；常见的等待给代码
func topOf(flat map[string]int64, files map[string]string, kind string, cls Classifier) []model.ProfileTopItem {
	names := make([]string, 0, len(flat))
	for fn := range flat {
		names = append(names, fn)
	}
	sort.Slice(names, func(i, j int) bool {
		if flat[names[i]] != flat[names[j]] {
			return flat[names[i]] > flat[names[j]]
		}
		return names[i] < names[j]
	})
	if len(names) > topSize {
		names = names[:topSize]
	}
	out := make([]model.ProfileTopItem, 0, len(names))
	for _, fn := range names {
		item := model.ProfileTopItem{Label: model.ProfileLabel{Raw: fn}, Value: flat[fn], Class: classOf(frame{fn: fn, file: files[fn]}, cls)}
		if kind == command.ProfileGoroutine {
			for _, w := range waitLabels {
				if strings.HasPrefix(fn, w.prefix) {
					item.Label.Code = w.code
					break
				}
			}
		}
		out = append(out, item)
	}
	return out
}

// noteOf 那一句结论：协程说停在哪儿（多数停在数据库调用上时单说）；CPU / 内存说占得最多的函数是自己的代码还是库
func noteOf(top []model.ProfileTopItem, total, dbBlocked int64, kind string) *model.ProfileNote {
	if total <= 0 || len(top) == 0 {
		return nil
	}
	pct := func(v int64) float64 { return float64(int(float64(v)/float64(total)*1000)) / 10 }
	if kind == command.ProfileGoroutine {
		if float64(dbBlocked) >= dbBlockedShare*float64(total) {
			return &model.ProfileNote{Code: NoteBlockedOnDB, Params: map[string]any{"count": dbBlocked, "pct": pct(dbBlocked)}}
		}
		return &model.ProfileNote{Code: NoteBlockedMost, Params: map[string]any{"function": top[0].Label.Raw, "count": top[0].Value, "pct": pct(top[0].Value)}}
	}
	code := NoteTopLib
	if top[0].Class == model.ProfileClassOwn {
		code = NoteTopOwn
	}
	return &model.ProfileNote{Code: code, Params: map[string]any{"function": top[0].Label.Raw, "pct": pct(top[0].Value)}}
}

// prune 转成接口的树：占比低于 pct 的子节点合成一个「其它」；子节点按值从大到小
func prune(n *node, name string, total int64, pct float64, cls Classifier) model.ProfileNode {
	class := classOf(frame{fn: n.name, file: n.file}, cls)
	if n.name == "" && n.file == "" {
		class = model.ProfileClassRoot // 根不是任何一段代码
	}
	out := model.ProfileNode{Name: name, Value: n.value, Class: class, Children: []model.ProfileNode{}}
	if n.blocked {
		out.Class = model.ProfileClassBlocked
	}
	min := int64(float64(total) * pct)
	kids := make([]*node, 0, len(n.children))
	for _, c := range n.children {
		kids = append(kids, c)
	}
	sort.Slice(kids, func(i, j int) bool {
		if kids[i].value != kids[j].value {
			return kids[i].value > kids[j].value
		}
		return kids[i].name < kids[j].name
	})
	var rest int64
	for _, c := range kids {
		if c.value < min || c.value == 0 {
			rest += c.value
			continue
		}
		out.Children = append(out.Children, prune(c, c.name, total, pct, cls))
	}
	if rest > 0 {
		out.Children = append(out.Children, model.ProfileNode{Name: "", Value: rest, Class: model.ProfileClassOther, Children: []model.ProfileNode{}})
	}
	return out
}

func gzipJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(v); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// treeFromGz 读回存下来的树
func treeFromGz(gz []byte) (model.ProfileNode, error) {
	var tree model.ProfileNode
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return tree, err
	}
	defer zr.Close()
	err = json.NewDecoder(zr).Decode(&tree)
	return tree, err
}
