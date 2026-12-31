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
			out[f.Path] = Existing{Head: f.Head, Size: f.Size}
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
