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
	"time"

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

// contend 另起一个程序，一直看它自己的同一个号码的 /dev/fd/N（里面是一个管道）
func contend(t *testing.T, number int) (stop func()) {
	t.Helper()
	const program = `pipe(R, W); dup2(fileno(R), $ARGV[0]) or die; print "ready\n"; close(STDOUT); while (1) { stat("/dev/fd/$ARGV[0]") }`
	other := exec.CommandContext(t.Context(), "/bin/sh", "-c", `ulimit -n 10240; exec /usr/bin/perl -MPOSIX -e "$0" "$1"`, program, strconv.Itoa(number))
	said, err := other.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	if text, err := io.ReadAll(said); err != nil || string(text) != "ready\n" {
		t.Fatalf("另一个程序没有跑起来：%q %v", text, err)
	}
	return func() { _ = other.Process.Kill(); _ = other.Wait() }
}

// openFor 一直打开，过了 wait 停；内容不对当场算失败
func openFor(t *testing.T, path, want string, wait time.Duration) (tried, refused int) {
	t.Helper()
	for until := time.Now().Add(wait); time.Now().Before(until); tried++ {
		content, err := fromStart(path)
		if err != nil {
			refused++
		} else if content != want {
			t.Fatalf("交出了 %q", content)
		}
	}
	return tried, refused
}

// 接收器顺着给它的那条路打不开了：放开，下一次看的时候换一个号码，又打得开
func TestMac_ChangesTheNumber(t *testing.T) {
	root := tree(t, "app/a.log")
	path := root + "/app/a.log"
	g := gateFor(t, Draw([]string{path}))
	g.Want([]string{path})
	before, given := int(g.held[path].file.Fd()), filepath.Join(g.dir, path)
	if before < lowestNumber {
		t.Errorf("还在用 %d 这个小号码", before)
	}
	link(t, "/dev/fd/9999", given) // 那个号码现在打不开
	if g.look(); g.held[path] != nil || g.states[0].State != machine.ReadDenied {
		t.Errorf("打不开也当成好好的：%v", g.states)
	}
	g.look()
	if content, err := fromStart(given); err != nil || content != "app/a.log" || g.states[0].State != machine.ReadOK || int(g.held[path].file.Fd()) == before {
		t.Errorf("没有换号码：%q %v %v", content, err, g.states)
	}
}

// 别的程序一直在看同一个号码，两边会互相打不开（先在一个平常的小号码上抢到过才算试了）：给接收器的读得到，内容始终是我们自己的那一个
func TestMac_OthersUseTheSameNumber(t *testing.T) {
	root := tree(t, "app/a.log")
	path := root + "/app/a.log"
	plain, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	stop := contend(t, int(plain.Fd()))
	tried, refused := openFor(t, byNumber(plain), "app/a.log", 2*time.Second)
	stop()
	t.Logf("小号码 %d：打开 %d 次，打不开 %d 次", plain.Fd(), tried, refused)
	if refused == 0 {
		t.Skip("没有抢到，等于没有试")
	}
	g := gateFor(t, Draw([]string{path}))
	g.Want([]string{path})
	before := int(g.held[path].file.Fd())
	defer contend(t, before)()
	given := filepath.Join(g.dir, path)
	tried, refused = openFor(t, given, "app/a.log", 2*time.Second)
	t.Logf("给接收器的 %d：打开 %d 次，打不开 %d 次", before, tried, refused)
	for range 20 {
		g.look()
	}
	if g.held[path] == nil {
		t.Fatalf("一直给不出去：%v", g.states)
	}
	tried, refused = openFor(t, given, "app/a.log", 2*time.Second)
	t.Logf("看过二十次以后是 %d：打开 %d 次，打不开 %d 次", g.held[path].file.Fd(), tried, refused)
	if refused > tried/100 {
		t.Error("还是常常打不开")
	}
}
