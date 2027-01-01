package profiles

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/pprof/profile"

	"AtlHyper/atlhyper_master/shared/model"
)

// testClassifier 测试用的规则：模块缓存与 Go 安装目录下的是库，其余是自己的代码；gopark 是等待函数
var testClassifier = Classifier{
	ClassOf: func(_, file string) string {
		if strings.Contains(file, "/pkg/mod/") || strings.HasPrefix(file, "/usr/local/go/src/") {
			return model.ProfileClassLib
		}
		return model.ProfileClassOwn
	},
	IsWait: func(fn string) bool { return fn == "runtime.gopark" },
}

type stack struct {
	frames [][2]string // 从叶到根：{函数, 文件}
	value  int64
}

// buildProfile 造一份剖析文件（gzip 的 protobuf，与 net/http/pprof 交回的一样）
func buildProfile(t *testing.T, sampleTypes [][2]string, valueAt int, stacks []stack) []byte {
	t.Helper()
	p := &profile.Profile{}
	for _, st := range sampleTypes {
		p.SampleType = append(p.SampleType, &profile.ValueType{Type: st[0], Unit: st[1]})
	}
	funcs := map[string]*profile.Function{}
	var nextID uint64 = 1
	for _, s := range stacks {
		var locs []*profile.Location
		for _, f := range s.frames {
			fn, ok := funcs[f[0]]
			if !ok {
				fn = &profile.Function{ID: nextID, Name: f[0], Filename: f[1]}
				funcs[f[0]] = fn
				p.Function = append(p.Function, fn)
				nextID++
			}
			loc := &profile.Location{ID: nextID, Line: []profile.Line{{Function: fn}}}
			nextID++
			p.Location = append(p.Location, loc)
			locs = append(locs, loc)
		}
		values := make([]int64, len(sampleTypes))
		values[valueAt] = s.value
		p.Sample = append(p.Sample, &profile.Sample{Location: locs, Value: values})
	}
	var buf bytes.Buffer
	if err := p.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParse_Goroutine(t *testing.T) {
	gopark := [2]string{"runtime.gopark", "/usr/local/go/src/runtime/proc.go"}
	raw := buildProfile(t, [][2]string{{"goroutine", "count"}}, 0, []stack{
		// 自己的代码等数据库：停住的地方 = 离 gopark 最近的自己的代码
		{[][2]string{gopark, {"database/sql.(*DB).conn", "/usr/local/go/src/database/sql/sql.go"}, {"shop/order.(*Repo).Get", "/app/order/repo.go"}, {"shop/httpapi.(*Handler).PostCheckout", "/app/httpapi/h.go"}}, 16},
		// 全是库：取入口函数
		{[][2]string{gopark, {"net/http.(*persistConn).readLoop", "/usr/local/go/src/net/http/transport.go"}}, 38},
		// 正在跑，不是停住的
		{[][2]string{{"shop/order.priceItems", "/app/order/price.go"}, {"shop/httpapi.(*Handler).PostCheckout", "/app/httpapi/h.go"}}, 1},
	})
	got, err := Parse(raw, "goroutine", testClassifier)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total.Value != 55 || got.Total.Unit != "goroutines" {
		t.Errorf("总量：%+v", got.Total)
	}
	if got.Top[0].Label.Raw != "net/http.(*persistConn).readLoop" || got.Top[0].Label.Code != "profile.idle_conns" || got.Top[0].Value != 38 {
		t.Errorf("第一行是空闲连接：%+v", got.Top[0])
	}
	if got.Top[1].Label.Raw != "shop/order.(*Repo).Get" || got.Top[1].Class != model.ProfileClassOwn || got.Top[1].Label.Code != "" {
		t.Errorf("第二行是自己的代码停住的地方：%+v", got.Top[1])
	}
	if got.Note == nil || got.Note.Code != NoteBlockedMost || got.Note.Params["count"] != int64(38) {
		t.Errorf("数据库只占 16/55，不到三成：%+v", got.Note)
	}
	tree, err := treeFromGz(got.TreeGz)
	if err != nil {
		t.Fatal(err)
	}
	if tree.Value != 55 || len(tree.Children) != 2 || tree.Class != model.ProfileClassRoot {
		t.Fatalf("根：%+v", tree)
	}
	// 全是库的等待协程：入口函数不标「停住」（它是共用节点，标了会整段变色）
	for _, c := range tree.Children {
		if c.Name == "net/http.(*persistConn).readLoop" && c.Class != model.ProfileClassLib {
			t.Errorf("全是库的协程不标停住：%+v", c)
		}
	}
	// 根 → PostCheckout(17) → Repo.Get(16，停住的地方) → database/sql → gopark
	post := tree.Children[1]
	if post.Name != "shop/httpapi.(*Handler).PostCheckout" || post.Value != 17 || post.Class != model.ProfileClassOwn {
		t.Errorf("PostCheckout：%+v", post)
	}
	var repo *model.ProfileNode
	for i := range post.Children {
		if post.Children[i].Name == "shop/order.(*Repo).Get" {
			repo = &post.Children[i]
		}
	}
	if repo == nil || repo.Class != model.ProfileClassBlocked {
		t.Errorf("停住的地方标 blocked：%+v", post.Children)
	}
}

func TestParse_GoroutineMostlyDB(t *testing.T) {
	gopark := [2]string{"runtime.gopark", "/usr/local/go/src/runtime/proc.go"}
	raw := buildProfile(t, [][2]string{{"goroutine", "count"}}, 0, []stack{
		{[][2]string{gopark, {"database/sql.(*DB).conn", "/usr/local/go/src/database/sql/sql.go"}, {"shop/order.(*Repo).Get", "/app/order/repo.go"}}, 40},
		{[][2]string{gopark, {"runtime.gcBgMarkWorker", "/usr/local/go/src/runtime/mgc.go"}}, 10},
	})
	got, err := Parse(raw, "goroutine", testClassifier)
	if err != nil {
		t.Fatal(err)
	}
	if got.Note == nil || got.Note.Code != NoteBlockedOnDB || got.Note.Params["count"] != int64(40) || got.Note.Params["pct"] != 80.0 {
		t.Errorf("多数停在数据库：%+v", got.Note)
	}
	if got.Top[1].Label.Code != "profile.runtime_bg" {
		t.Errorf("运行时后台：%+v", got.Top[1])
	}
}

func TestParse_CPUAndPrune(t *testing.T) {
	stacks := []stack{
		{[][2]string{{"shop/order.priceItems", "/app/order/price.go"}, {"main.main", "/app/main.go"}}, 9_000},
		{[][2]string{{"encoding/json.Marshal", "/usr/local/go/src/encoding/json/encode.go"}, {"main.main", "/app/main.go"}}, 980},
	}
	// 20 个各占 0.1% 的小函数：裁剪时合成「其它」
	for i := 0; i < 20; i++ {
		stacks = append(stacks, stack{[][2]string{{"shop/tiny.F" + string(rune('a'+i)), "/app/tiny.go"}, {"main.main", "/app/main.go"}}, 1})
	}
	raw := buildProfile(t, [][2]string{{"samples", "count"}, {"cpu", "nanoseconds"}}, 1, stacks)
	got, err := Parse(raw, "cpu", testClassifier)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total.Value != 10_000 || got.Total.Unit != "nanoseconds" {
		t.Errorf("取 cpu 那一列：%+v", got.Total)
	}
	if got.Note == nil || got.Note.Code != NoteTopOwn || got.Note.Params["pct"] != 90.0 {
		t.Errorf("占得最多的是自己的代码：%+v", got.Note)
	}
	if len(got.Top) != topSize {
		t.Errorf("只列前 %d 个：%d", topSize, len(got.Top))
	}
	tree, _ := treeFromGz(got.TreeGz)
	main := tree.Children[0]
	last := main.Children[len(main.Children)-1]
	if len(main.Children) != 3 || last.Class != model.ProfileClassOther || last.Value != 20 || last.Name != "" {
		t.Errorf("小于 0.5%% 的合成「其它」：%+v", main.Children)
	}
}

func TestParse_Bad(t *testing.T) {
	if _, err := Parse([]byte("not a profile"), "cpu", testClassifier); err == nil {
		t.Error("不是剖析文件要报错")
	}
	if _, err := Parse(nil, "block", testClassifier); err == nil {
		t.Error("不认识的种类")
	}
}
