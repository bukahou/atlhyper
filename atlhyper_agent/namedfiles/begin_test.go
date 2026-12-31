package namedfiles

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"AtlHyper/model_v3/machine"
)

// begin 开始读刚点名的，回来的是交给接收器说「算读过了」的那几个：路径 → 开头与一共多长
func begin(t *testing.T, g *Gate) map[string]Existing {
	t.Helper()
	out := map[string]Existing{}
	g.Begin(4, func(files []Existing) error {
		for _, f := range files {
			out[f.Path] = Existing{Head: f.Head, Size: f.Size, Again: f.Again}
		}
		return nil
	})
	return out
}

// 刚点名的在开始读之前不给接收器看；开始读时说得出原来有多少。空的、还没有的没有什么要跳过
func TestBegin_WhatWasThereBefore(t *testing.T) {
	root := tree(t, "app/a.log", "app/short")
	write(t, root+"/app/short", "ab")
	write(t, root+"/app/empty", "")
	files := []string{root + "/app/a.log", root + "/app/short", root + "/app/empty", root + "/app/later"}
	g := gateFor(t, Draw(files))
	if got, fresh := g.Want(files); !slices.Equal(states(got), []string{"ok", "ok", "ok", "missing"}) || !slices.Equal(fresh, files) || len(given(t, g)) != 0 {
		t.Fatalf("%v %v，接收器看得到 %v", got, fresh, given(t, g))
	}
	if got, want := begin(t, g), (map[string]Existing{files[0]: {Head: []byte("app/"), Size: 9}, files[1]: {Head: []byte("ab"), Size: 2}}); !reflect.DeepEqual(got, want) {
		t.Errorf("原来就有的 %v", got)
	}
	if got := given(t, g); len(got) != 3 {
		t.Errorf("开始读之后看得到 %v", got)
	}
	if _, fresh := g.Want(files); len(fresh) != 0 || len(begin(t, g)) != 0 {
		t.Errorf("还当成刚点名的：%v", fresh)
	}
}

// 重新起来：记着在读的几条不算刚点名的，停着时轮转出来的、新来的都不跳过；多点名的那一条才跳过。
// 两条都说到的文件算在早就在读的那一条里，不管哪一条写在前面
func TestBegin_AfterRestart(t *testing.T) {
	root := tree(t, "app/a.log", "app/b.txt")
	old, more := root+"/app/a.log", root+"/app/*"
	dir, record, list := filepath.Join(t.TempDir(), "named"), filepath.Join(t.TempDir(), "reading"), Draw([]string{old, more})
	again := func() *Gate {
		g, err := NewGate(dir, record, list)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	g := again()
	g.Want([]string{old})
	begin(t, g)

	if err := os.Rename(old, root+"/elsewhere"); err != nil {
		t.Fatal(err)
	}
	write(t, old, "停着时轮转出来的")
	g = again()
	if _, fresh := g.Want([]string{more, old}); !slices.Equal(fresh, []string{more}) || len(given(t, g)) != 1 {
		t.Fatalf("刚点名的 %v，看得到 %v", fresh, given(t, g))
	}
	if got := begin(t, g); len(got) != 1 || got[root+"/app/b.txt"].Size == 0 {
		t.Errorf("跳过的 %v", got)
	}

	// 主控不要了的划掉；又要了就是刚点名的
	g = again()
	g.Want([]string{more})
	g = again()
	if _, fresh := g.Want([]string{more, old}); !slices.Equal(fresh, []string{old}) {
		t.Errorf("又点名的 %v", fresh)
	}
}

// 原来就开着的文件换了一条写法来点名：一直给接收器看着，不跳过；这时候正好轮转了也一样
func TestBegin_SameFileUnderAnotherName(t *testing.T) {
	root := tree(t, "app/a.log")
	one, all := root+"/app/a.log", root+"/app/*.log"
	g := gateFor(t, Draw([]string{one, all}))
	readNow(g, []string{one})
	if _, fresh := g.Want([]string{all}); !slices.Equal(fresh, []string{all}) || len(given(t, g)) != 1 {
		t.Fatalf("刚点名的 %v，看得到 %v", fresh, given(t, g))
	}
	if err := os.Rename(one, one+".1"); err != nil {
		t.Fatal(err)
	}
	write(t, one, "轮转出来的")
	if got := begin(t, g); len(got) != 0 || given(t, g)[one] != "轮转出来的" {
		t.Errorf("跳过了 %v，看得到 %v", got, given(t, g))
	}
}

// 主控去掉过又点名的说得出来，中间重新起来过也一样；去掉的那一阵里别的条目一直在读的（换了个名字也算）不在内
func TestBegin_NamedAgain(t *testing.T) {
	root := tree(t, "app/a.log", "app/b.log", "app/c.log")
	link(t, "c.log", root+"/app/current")
	a, b, c, all, current := root+"/app/a.log", root+"/app/b.log", root+"/app/c.log", root+"/app/*.log", root+"/app/current"
	dir, record, list := filepath.Join(t.TempDir(), "named"), filepath.Join(t.TempDir(), "reading"), Draw([]string{a, b, all, current})
	again := func(t *testing.T) *Gate {
		g, err := NewGate(dir, record, list)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	for name, restart := range map[string]bool{"一直跑着": false, "去掉之后重新起来过": true} {
		t.Run(name, func(t *testing.T) {
			_ = os.Remove(record)
			g := again(t)
			g.Want([]string{all, a, current})
			for path, one := range begin(t, g) {
				if one.Again {
					t.Errorf("第一次点名的也算去掉过：%s", path)
				}
			}
			g.Want([]string{a, current})
			if restart {
				g = again(t)
				if _, fresh := g.Want([]string{a, current}); len(fresh) != 0 {
					t.Fatalf("在读的当成了刚点名的：%v", fresh)
				}
			}
			g.Want([]string{all, a, current, b}) // b.log 自己的那一条没有去掉过，可是这一阵没有人在读
			got := begin(t, g)
			if len(got) != 2 || !got[b].Again || got[c].Again {
				t.Errorf("又点名时说的 %v", got)
			}
			g = again(t)
			if _, fresh := g.Want([]string{all, a, current, b}); len(fresh) != 0 || len(given(t, g)) != 4 {
				t.Errorf("开始读了之后还当成刚点名的：%v", fresh)
			}
			g.Want([]string{b}) // 换了一条写法：* 去掉了，b.log 还在读
			g.Want([]string{all})
			if got := begin(t, g); len(got) != 2 || !got[a].Again || !got[c].Again {
				t.Errorf("再去掉、再点名一次 %v", got)
			}
		})
	}
}

// 早先的记录只有在读的几条：照样认得，去掉、又点名的也说得出来。没有记录的不算去掉过
func TestBegin_OldRecord(t *testing.T) {
	root := tree(t, "a.log")
	file, record := root+"/a.log", filepath.Join(t.TempDir(), "reading")
	write(t, record, `["`+file+`"]`)
	g, err := NewGate(filepath.Join(t.TempDir(), "named"), record, Draw([]string{file}))
	if err != nil {
		t.Fatal(err)
	}
	if _, fresh := g.Want([]string{file}); len(fresh) != 0 {
		t.Fatalf("在读的当成了刚点名的：%v", fresh)
	}
	g.Want(nil)
	g.Want([]string{file})
	if got := begin(t, g); !got[file].Again {
		t.Errorf("又点名时说的 %v", got)
	}
}

// 读不了的不算开始读了：等读得了的那一刻再算。名单上没有的更不算
func TestBegin_NotReadableYet(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root 什么都读得到")
	}
	root := tree(t, "app/a.log")
	file := root + "/app/a.log"
	if err := os.Chmod(root+"/app", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root+"/app", 0o755) })
	g := gateFor(t, []Allowed{{Pattern: file, Real: file}})
	if got, fresh := g.Want([]string{file, root + "/other"}); !slices.Equal(states(got), []string{"denied", "not_allowed"}) || len(fresh) != 0 {
		t.Fatalf("%v %v", got, fresh)
	}
	if err := os.Chmod(root+"/app", 0o755); err != nil {
		t.Fatal(err)
	}
	g.look()
	if _, fresh := g.Want([]string{file, root + "/other"}); !slices.Equal(fresh, []string{file}) {
		t.Errorf("读得了之后 %v", fresh)
	}
	if got := begin(t, g); got[file].Size == 0 {
		t.Errorf("跳过的 %v", got)
	}
}

// 没有跳过成、记录写坏了：照样读，不会一个都不收
func TestBegin_Failures(t *testing.T) {
	root := tree(t, "a.log")
	file, record := root+"/a.log", filepath.Join(t.TempDir(), "reading")
	write(t, record, "{")
	g, err := NewGate(filepath.Join(t.TempDir(), "named"), record, Draw([]string{file}))
	if err != nil {
		t.Fatal(err)
	}
	g.Want([]string{file})
	g.Begin(4, func([]Existing) error { return errors.New("盘满了") })
	if got, _ := g.Want([]string{file}); got[0].State != machine.ReadOK || len(given(t, g)) != 1 {
		t.Errorf("%v %v", got, given(t, g))
	}
	if content, err := os.ReadFile(record); err != nil || !strings.Contains(string(content), "a.log") {
		t.Errorf("记下的 %q %v", content, err)
	}
}
