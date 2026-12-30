package namedfiles

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"AtlHyper/model_v3/machine"
)

func only(t *testing.T, pattern string) (machine.ReadState, map[string]string) {
	t.Helper()
	g := gateFor(t, Draw([]string{pattern}))
	return g.Want([]string{pattern})[0].State, given(t, g)
}

// 大小写、数据卷的两种写法都是同一个文件：照人写的读得到
func TestMac_Spellings(t *testing.T) {
	root := tree(t, "Logs/App.log")
	if _, err := os.Stat(root + "/logs/app.log"); err != nil {
		t.Skip("这个盘分大小写")
	}
	for _, pattern := range []string{"/logs/app.log", "/logs/*.log", "/Logs/APP.LOG"} {
		if state, got := only(t, root+pattern); state != machine.ReadOK || len(got) != 1 {
			t.Errorf("%s：%s %v", pattern, state, got)
		}
	}
	twice := "/System/Volumes/Data" + root + "/Logs/App.log"
	if _, err := os.Stat(twice); err != nil {
		t.Fatalf("数据卷不在那里：%v", err)
	}
	if state, got := only(t, twice); state != machine.ReadOK || got[twice] != "Logs/App.log" {
		t.Errorf("照数据卷写的：%s %v", state, got)
	}
}

// 点名的时候还没有那个目录，路径里有系统自带的软链接（/var、/tmp）：以后有了照样读得到
func TestMac_DirectoryComesLater(t *testing.T) {
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err != nil || real == root {
		t.Fatalf("临时目录里没有软链接，等于没有试：%s %v", real, err)
	}
	pattern := root + "/shop/logs/*.log"
	g := gateFor(t, Draw([]string{pattern}))
	if got := states(g.Want([]string{pattern})); !slices.Equal(got, []string{"missing"}) {
		t.Errorf("还没有的时候 %q", got)
	}
	write(t, root+"/shop/logs/a.log", "后来的")
	g.look()
	if got := given(t, g); got[root+"/shop/logs/a.log"] != "后来的" {
		t.Errorf("有了以后 %v %v", g.states, got)
	}
}

// Mac 上谁都能给别人的文件另起一个名字，放进点名的目录：不读
func TestMac_HardLinks(t *testing.T) {
	root := tree(t, "app/a.log", "secret/passwords")
	if err := os.Link(root+"/secret/passwords", root+"/app/x.log"); err != nil {
		t.Fatal(err)
	}
	for pattern, want := range map[string]int{root + "/app/*.log": 1, root + "/app/x.log": 0} {
		state, got := only(t, pattern)
		if state != machine.ReadDenied || len(got) != want || got[root+"/app/x.log"] != "" {
			t.Errorf("%s：%s %v", pattern, state, got)
		}
	}
	if err := os.Link("/private/etc/hosts", root+"/hosts"); err != nil { // 只为知道这个系统让不让
		t.Logf("给 root 的文件另起一个名字：%v", err)
	} else {
		t.Log("给 root 的文件另起一个名字：让")
	}
	// 装的时候另有名字，装好以后换成一个软链接：名单上记的不能是别处的那一个
	named := root + "/app/x.log"
	g := gateFor(t, Draw([]string{named}))
	link(t, root+"/secret/passwords", named)
	if got := states(g.Want([]string{named})); !slices.Equal(got, []string{"not_allowed"}) || len(given(t, g)) != 0 {
		t.Errorf("换成软链接以后 %q %v", got, given(t, g))
	}
}

// 解析好之后、打开之前，中间那一层目录被换成软链接：打不开，不会跟着去
func TestMac_NoLinkAnywhere(t *testing.T) {
	root := tree(t, "app/logs/a.log", "secret/a.log")
	if err := os.Rename(root+"/app/logs", root+"/app/before"); err != nil {
		t.Fatal(err)
	}
	link(t, root+"/secret", root+"/app/logs")
	if f, err := openReal(root+"/app/logs/a.log", os.O_RDONLY); err == nil {
		t.Errorf("跟着去了 %s", f.Name())
	} else if !strings.Contains(err.Error(), "symbolic links") {
		t.Errorf("因为别的打不开：%v", err)
	}
}

// 别的程序一直在看同一个号码的 /dev/fd/N（里面是一个管道），两边会互相打不开：换一个号码，接着读得到；打开的始终是我们自己的那一个
func TestMac_OthersUseTheSameNumber(t *testing.T) {
	root := tree(t, "app/a.log")
	pattern := root + "/app/*.log"
	g := gateFor(t, Draw([]string{pattern}))
	g.Want([]string{pattern})
	number := func() string { return strconv.Itoa(int(g.held[root+"/app/a.log"].file.Fd())) }
	before := number()
	if n, _ := strconv.Atoi(before); n < lowestNumber {
		t.Errorf("还在用 %s 这个小号码", before)
	}
	other := exec.CommandContext(t.Context(), "/bin/sh", "-c", `ulimit -n 10240; exec /usr/bin/perl -MPOSIX -e "$0" "$1"`, `pipe(R, W); dup2(fileno(R), $ARGV[0]) or die; print "ready\n"; close(STDOUT); while (1) { stat("/dev/fd/$ARGV[0]") }`, before)
	said, err := other.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Process.Kill(); _ = other.Wait() }()
	if text, err := io.ReadAll(said); err != nil || string(text) != "ready\n" {
		t.Fatalf("另一个程序没有跑起来：%q %v", text, err)
	}

	given, refused := filepath.Join(g.dir, root, "app/a.log"), 0
	for range 1000 {
		if _, err := fromStart(given); err != nil {
			refused++
		}
	}
	t.Logf("抢着 %s 的时候，打开 1000 次，打不开 %d 次", before, refused)
	if refused == 0 {
		t.Error("没有抢到，等于没有试")
	}
	for range 20 {
		if g.look(); g.held[root+"/app/a.log"] != nil && number() != before {
			break
		}
	}
	if len(g.held) != 1 || number() == before || g.states[0].State != machine.ReadOK {
		t.Fatalf("没有换号码：%v", g.states)
	}
	for range 1000 {
		if content, err := fromStart(given); err != nil || content != "app/a.log" {
			t.Fatalf("换成 %s 之后 %q %v", number(), content, err)
		}
	}
}
