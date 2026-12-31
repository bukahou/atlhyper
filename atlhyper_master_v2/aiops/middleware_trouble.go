package aiops

import (
	"math"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master_v2/wording"
	"AtlHyper/model_v3/middleware"
)

// 自带检测「数据库、缓存出问题」：集群里认得出的一套 TiDB、Redis……。一套一件，换了实例、又多了一样不对都还是这一件

// DetectorMiddlewareTrouble 与 model.DetectorKey 里的同一个值（model 引用本包，这里引不了它）
const DetectorMiddlewareTrouble = "middleware_trouble"

// EntityMiddleware 主体键里的类型：命名空间/middleware/种类/名字。它在自己的命名空间里，按命名空间定的静默、路由管得到它
const EntityMiddleware = "middleware"

// MiddlewareTrouble 是哪一套、哪几样不对
type MiddlewareTrouble struct {
	ID        string `json:"id"` // 种类/命名空间/名字，与中间件清单里的同一个
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Label     string `json:"label"` // 给人看的：Redis shop/cache
	// Findings 要紧的在前；主控重启之后只记得是哪一套时为空
	Findings []MiddlewareFact `json:"findings"`
	// Over 不是因为好了才结束的：ItemOverQuiet（自动采集关了）、ItemOverGone（集群里没有这一套了）
	Over string `json:"over,omitempty"`
}

// MiddlewareFact 一样不对。Code 与几个数的意思照 model.MiddlewareFinding
type MiddlewareFact struct {
	Code string `json:"code"`
	Tone string `json:"tone"`
	// Pod 最要紧的那一个实例，说的是整套的为空；Instances 几个实例都这样
	Pod       string   `json:"pod,omitempty"`
	Instances int      `json:"instances,omitempty"`
	Value     *float64 `json:"value,omitempty"`
	Limit     *float64 `json:"limit,omitempty"`
	Pct       *float64 `json:"pct,omitempty"`
	Seconds   *int64   `json:"seconds,omitempty"`
}

// MiddlewareID 事件的主体（命名空间，「种类/名字」）是清单里的哪一套；不是这种写法的为空串
func MiddlewareID(namespace, name string) string {
	kind, one, ok := strings.Cut(name, "/")
	if !ok {
		return ""
	}
	return kind + "/" + namespace + "/" + one
}

// NewMiddlewareTrouble 照编号（种类/命名空间/名字）写出是哪一套
func NewMiddlewareTrouble(id string) *MiddlewareTrouble {
	kind, rest, _ := strings.Cut(id, "/")
	namespace, name, _ := strings.Cut(rest, "/")
	return &MiddlewareTrouble{ID: id, Kind: kind, Namespace: namespace, Name: name, Label: middleware.KindLabel(kind) + " " + namespace + "/" + name, Findings: []MiddlewareFact{}}
}

// ItemEntityKey 一样东西的主体键。中间件的写在它自己的命名空间里；机器上的东西不属于哪个命名空间
func ItemEntityKey(kind, target string) string {
	if kind == EntityMiddleware {
		m := NewMiddlewareTrouble(target)
		return EntityKey(m.Namespace, EntityMiddleware, m.Kind+"/"+m.Name)
	}
	return EntityKey("", kind, target)
}

// IsItemDetector 这一项检测说的是一样东西：机器上的、一台机器的盘与内存，或集群里的一套中间件
func IsItemDetector(key string) bool {
	return IsMachineItemDetector(key) || key == DetectorMiddlewareTrouble || key == DetectorHardwareFailing
}

// MiddlewareOf 说的是一套中间件时给出是哪一套、怎样了；别的为 nil
func (d *DetectorTrigger) MiddlewareOf() *MiddlewareTrouble {
	switch {
	case d == nil || d.Key != DetectorMiddlewareTrouble:
		return nil
	case d.Middleware != nil:
		return d.Middleware
	}
	return NewMiddlewareTrouble(d.Target)
}

// TitleIn 是哪一套、最要紧的那一样
func (m *MiddlewareTrouble) TitleIn(c *wording.Copy) string {
	code := ""
	if len(m.Findings) > 0 {
		code = m.Findings[0].Code
	}
	return c.Middleware.Title(m.Label, code)
}

// middlewareMore 最要紧的那一样之外，最多再说几样
const middlewareMore = 2

// NotesIn 标题后面接的几段：最要紧的那一样多少，另外还有哪几样
func (m *MiddlewareTrouble) NotesIn(c *wording.Copy) (notes []string) {
	for i := range m.Findings {
		f := &m.Findings[i]
		text := f.wordsIn(c)
		if i > 0 {
			text = wording.Fill(c.Middleware.Also, "problem", c.Middleware.Problems[f.Code], "note", text)
		}
		if notes = append(notes, text); i == middlewareMore {
			break
		}
	}
	return notes
}

func (f *MiddlewareFact) wordsIn(c *wording.Copy) string {
	line := c.Middleware.Notes[f.Code]
	count, size := func(v float64) string { return strconv.Itoa(int(math.Round(v))) }, func(v float64) string { return wording.SizeText(int64(v)) }
	amount := count
	switch f.Code {
	case middlewareMemoryFull:
		amount = size
	case middlewareLagging:
		amount = size
		if f.Seconds != nil && (f.Value == nil || *f.Seconds >= middleware.SilentSeconds) {
			line = c.Middleware.Silent
		}
	}
	text := func(v *float64, write func(float64) string) string {
		if v == nil {
			return "?"
		}
		return write(*v)
	}
	seconds := ""
	if f.Seconds != nil {
		seconds = strconv.FormatInt(*f.Seconds, 10)
	}
	out := wording.Fill(line, "pod", f.Pod, "n", text(f.Value, amount), "limit", text(f.Limit, amount),
		"pct", text(f.Pct, func(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) }), "seconds", seconds)
	if f.Instances > 1 {
		out += wording.Fill(c.Middleware.Several, "n", f.Instances)
	}
	return out
}

// 与 model.MiddlewareStatus* 同一个值（model 引用本包，这里引不了它）
const (
	middlewareMemoryFull = "memory_full"
	middlewareLagging    = "lagging"
)
